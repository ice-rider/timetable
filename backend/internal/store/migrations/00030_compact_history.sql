-- +goose Up
-- Store immutable, content-addressed schedule states beside the authoritative schedule rows.
-- The schedule and assignment tables remain the recovery source and are never removed here.
CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE planning_state_records (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    dataset_version_id bigint NOT NULL REFERENCES dataset_versions(id),
    calendar_hash text NOT NULL CHECK (calendar_hash ~ '^[0-9a-f]{64}$'),
    content_hash text NOT NULL CHECK (content_hash ~ '^[0-9a-f]{64}$'),
    record_kind text NOT NULL CHECK (record_kind IN ('snapshot','delta')),
    parent_record_id bigint,
    delta_depth integer NOT NULL CHECK (delta_depth >= 0),
    payload jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (dataset_version_id,id),
    UNIQUE (dataset_version_id,content_hash,record_kind),
    FOREIGN KEY (dataset_version_id,parent_record_id)
        REFERENCES planning_state_records(dataset_version_id,id),
    CHECK ((record_kind='snapshot' AND parent_record_id IS NULL AND delta_depth=0)
        OR (record_kind='delta' AND parent_record_id IS NOT NULL AND delta_depth BETWEEN 1 AND 20))
);

CREATE TABLE planning_version_states (
    version_id bigint PRIMARY KEY REFERENCES planning_versions(id),
    record_id bigint NOT NULL REFERENCES planning_state_records(id),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE planning_state_checkpoints (
    version_id bigint NOT NULL REFERENCES planning_versions(id),
    record_id bigint NOT NULL REFERENCES planning_state_records(id),
    reason text NOT NULL CHECK (reason IN ('approval')),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY(version_id,reason)
);

-- +goose StatementBegin
CREATE FUNCTION validate_planning_state_dataset() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE expected_dataset bigint; actual_dataset bigint;
BEGIN
    SELECT scenario.dataset_version_id INTO STRICT expected_dataset
    FROM planning_versions version JOIN planning_scenarios scenario ON scenario.id=version.scenario_id
    WHERE version.id=NEW.version_id;
    SELECT dataset_version_id INTO STRICT actual_dataset FROM planning_state_records WHERE id=NEW.record_id;
    IF expected_dataset IS DISTINCT FROM actual_dataset THEN
        RAISE EXCEPTION 'planning state record belongs to another dataset version' USING ERRCODE='check_violation';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER planning_version_state_dataset_guard BEFORE INSERT ON planning_version_states
    FOR EACH ROW EXECUTE FUNCTION validate_planning_state_dataset();
CREATE TRIGGER planning_state_checkpoint_dataset_guard BEFORE INSERT ON planning_state_checkpoints
    FOR EACH ROW EXECUTE FUNCTION validate_planning_state_dataset();

CREATE TRIGGER immutable_planning_state_record BEFORE UPDATE OR DELETE ON planning_state_records
    FOR EACH ROW EXECUTE FUNCTION immutable_dataset_record();
CREATE TRIGGER immutable_planning_version_state BEFORE UPDATE OR DELETE ON planning_version_states
    FOR EACH ROW EXECUTE FUNCTION immutable_dataset_record();
CREATE TRIGGER immutable_planning_state_checkpoint BEFORE UPDATE OR DELETE ON planning_state_checkpoints
    FOR EACH ROW EXECUTE FUNCTION immutable_dataset_record();

-- State is a JSON object keyed by stable curriculum occurrence ID. Its values contain only
-- assignment state, not reference data which is already held by dataset_snapshots.
-- Archived assignments are translated back to stable lesson/room IDs through their source
-- dataset snapshot, so a later branch can still be compacted after dataset replacement.
-- +goose StatementBegin
CREATE FUNCTION load_planning_schedule_state(p_schedule_id bigint, p_dataset_version_id bigint)
RETURNS jsonb LANGUAGE plpgsql STABLE AS $$
DECLARE state jsonb; schedule_archived boolean; schedule_dataset bigint;
BEGIN
    SELECT archived,dataset_version_id INTO STRICT schedule_archived,schedule_dataset
    FROM schedules WHERE id=p_schedule_id;
    IF schedule_archived AND schedule_dataset IS DISTINCT FROM p_dataset_version_id THEN
        RAISE EXCEPTION 'archived schedule % belongs to another dataset version',p_schedule_id
            USING ERRCODE='check_violation';
    END IF;
    SELECT COALESCE(jsonb_object_agg(a.lesson_id::text, jsonb_build_object(
        'day',a.day,'period',a.period,'parity',a.parity,'room_id',a.room_id,'pinned',a.pinned,
        'duration',COALESCE(NULLIF(a.duration,0),1),'weeks',a.weeks,'alternating_with',COALESCE(a.alternating_with,0)
    ) ORDER BY a.lesson_id),'{}'::jsonb)
    INTO state FROM assignments a WHERE a.schedule_id=p_schedule_id;
    IF state <> '{}'::jsonb THEN RETURN state; END IF;

    SELECT COALESCE(jsonb_object_agg(COALESCE(lesson.value->>'ID',lesson.value->>'id')::bigint::text, jsonb_build_object(
        'day', (placement.value->'Slot'->>'Day')::integer,
        'period', (placement.value->'Slot'->>'Period')::integer,
        'parity', CASE COALESCE((placement.value->'Slot'->>'Parity')::integer,0)
            WHEN 0 THEN 'every' WHEN 1 THEN 'odd' WHEN 2 THEN 'even' END,
        'room_id', CASE WHEN COALESCE((placement.value->>'Room')::integer,-1) < 0 THEN NULL
            ELSE COALESCE(room.value->>'ID',room.value->>'id')::bigint END,
        'pinned', COALESCE((placement.value->>'Pinned')::boolean,false),
        'duration', COALESCE(NULLIF((placement.value->>'Duration')::integer,0),1),
        'weeks', COALESCE((placement.value->>'Weeks')::numeric,0),
        'alternating_with', COALESCE((placement.value->>'AlternatingWith')::bigint,0)
    ) ORDER BY lesson.ordinality),'{}'::jsonb)
    INTO state
    FROM archived_assignments archived
    JOIN schedules schedule ON schedule.id=archived.schedule_id
    JOIN dataset_snapshots snapshot ON snapshot.dataset_version_id=p_dataset_version_id
    CROSS JOIN LATERAL jsonb_array_elements(archived.placements) WITH ORDINALITY placement(value,ordinality)
    JOIN LATERAL jsonb_array_elements(COALESCE(snapshot.snapshot->'Input'->'Lessons',snapshot.snapshot->'input'->'lessons'))
        WITH ORDINALITY lesson(value,ordinality) ON lesson.ordinality=placement.ordinality
    LEFT JOIN LATERAL jsonb_array_elements(COALESCE(snapshot.snapshot->'Input'->'Rooms',snapshot.snapshot->'input'->'rooms'))
        WITH ORDINALITY room(value,ordinality)
        ON room.ordinality=(placement.value->>'Room')::integer+1
    WHERE archived.schedule_id=p_schedule_id AND schedule.dataset_version_id=p_dataset_version_id
      AND COALESCE((placement.value->>'Placed')::boolean,false);
    RETURN COALESCE(state,'{}'::jsonb);
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION restore_planning_state(p_record_id bigint)
RETURNS jsonb LANGUAGE plpgsql STABLE AS $$
DECLARE rec planning_state_records%ROWTYPE; state jsonb; key text;
BEGIN
    SELECT * INTO STRICT rec FROM planning_state_records WHERE id=p_record_id;
    IF rec.record_kind='snapshot' THEN
        state := rec.payload;
    ELSE
        state := restore_planning_state(rec.parent_record_id);
        FOR key IN SELECT jsonb_array_elements_text(rec.payload->'remove') LOOP
            state := state - key;
        END LOOP;
        state := state || COALESCE(rec.payload->'upsert','{}'::jsonb);
    END IF;
    IF encode(digest(convert_to(rec.calendar_hash || ':' || state::text,'UTF8'),'sha256'),'hex') <> rec.content_hash THEN
        RAISE EXCEPTION 'planning history content hash mismatch for record %',p_record_id
            USING ERRCODE='data_corrupted';
    END IF;
    RETURN state;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION write_planning_version_state(
    p_version_id bigint,p_dataset_version_id bigint,p_schedule_id bigint,p_parent_version_id bigint,p_force_snapshot boolean
) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE current_state jsonb; parent_record bigint; parent_state jsonb; parent_depth integer;
        v_hash text; v_calendar_hash text; parent_calendar_hash text; upserts jsonb; removed jsonb; delta_payload jsonb;
        v_kind text; v_payload jsonb; v_depth integer; record_id bigint;
BEGIN
    IF p_parent_version_id IS NOT NULL THEN
        SELECT checkpoint.record_id INTO parent_record FROM planning_state_checkpoints checkpoint
        WHERE checkpoint.version_id=p_parent_version_id ORDER BY checkpoint.created_at DESC LIMIT 1;
        IF parent_record IS NULL THEN
            SELECT version_state.record_id INTO parent_record FROM planning_version_states version_state
            WHERE version_state.version_id=p_parent_version_id;
        END IF;
    END IF;

    IF p_schedule_id IS NULL AND parent_record IS NOT NULL THEN
        current_state := restore_planning_state(parent_record);
        SELECT calendar_hash INTO STRICT v_calendar_hash FROM planning_state_records WHERE id=parent_record;
    ELSIF p_schedule_id IS NULL THEN
        current_state := '{}'::jsonb;
        v_calendar_hash := encode(digest(convert_to('','UTF8'),'sha256'),'hex');
    ELSE
        current_state := load_planning_schedule_state(p_schedule_id,p_dataset_version_id);
        SELECT encode(digest(convert_to(COALESCE(teaching_calendar::text,''),'UTF8'),'sha256'),'hex')
          INTO STRICT v_calendar_hash FROM schedules WHERE id=p_schedule_id;
    END IF;
    v_hash := encode(digest(convert_to(v_calendar_hash || ':' || current_state::text,'UTF8'),'sha256'),'hex');

    IF parent_record IS NOT NULL THEN
        parent_state := restore_planning_state(parent_record);
        SELECT delta_depth,calendar_hash INTO parent_depth,parent_calendar_hash FROM planning_state_records WHERE id=parent_record;
        IF current_state=parent_state AND v_calendar_hash=parent_calendar_hash AND NOT p_force_snapshot THEN RETURN parent_record; END IF;
    ELSE
        parent_depth := 0;
    END IF;

    IF p_force_snapshot THEN
        SELECT id INTO record_id FROM planning_state_records
        WHERE dataset_version_id=p_dataset_version_id AND planning_state_records.content_hash=v_hash
          AND planning_state_records.record_kind='snapshot';
        IF record_id IS NOT NULL THEN RETURN record_id; END IF;
        v_kind := 'snapshot'; v_payload := current_state; v_depth := 0; parent_record := NULL;
    ELSE
        SELECT id INTO record_id FROM planning_state_records
        WHERE dataset_version_id=p_dataset_version_id AND planning_state_records.content_hash=v_hash
        ORDER BY CASE planning_state_records.record_kind WHEN 'snapshot' THEN 0 ELSE 1 END LIMIT 1;
        IF record_id IS NOT NULL THEN RETURN record_id; END IF;
        v_kind := 'snapshot'; v_payload := current_state; v_depth := 0;
        IF parent_record IS NOT NULL AND v_calendar_hash=parent_calendar_hash AND parent_depth < 20 THEN
            SELECT COALESCE(jsonb_object_agg(current_item.key,current_item.value),'{}'::jsonb)
              INTO upserts FROM jsonb_each(current_state) current_item
              WHERE parent_state->current_item.key IS DISTINCT FROM current_item.value;
            SELECT COALESCE(jsonb_agg(parent_item.key ORDER BY parent_item.key),'[]'::jsonb)
              INTO removed FROM jsonb_each(parent_state) parent_item
              WHERE NOT (current_state ? parent_item.key);
            delta_payload := jsonb_build_object('upsert',upserts,'remove',removed);
            IF octet_length(delta_payload::text)*100 <= octet_length(current_state::text)*30 THEN
                v_kind := 'delta'; v_payload := delta_payload; v_depth := parent_depth+1;
            END IF;
        END IF;
        IF v_kind='snapshot' THEN parent_record := NULL; END IF;
    END IF;

    INSERT INTO planning_state_records(dataset_version_id,calendar_hash,content_hash,record_kind,parent_record_id,delta_depth,payload)
    VALUES(p_dataset_version_id,v_calendar_hash,v_hash,v_kind,parent_record,v_depth,v_payload)
    ON CONFLICT(dataset_version_id,content_hash,record_kind) DO NOTHING
    RETURNING id INTO record_id;
    IF record_id IS NULL THEN
        SELECT id INTO STRICT record_id FROM planning_state_records
        WHERE dataset_version_id=p_dataset_version_id AND planning_state_records.content_hash=v_hash
          AND planning_state_records.record_kind=v_kind;
    END IF;
    RETURN record_id;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION attach_planning_version_state() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE dataset_id bigint; record_id bigint;
BEGIN
    SELECT dataset_version_id INTO STRICT dataset_id FROM planning_scenarios WHERE id=NEW.scenario_id;
    record_id := write_planning_version_state(NEW.id,dataset_id,NEW.schedule_id,NEW.parent_id,
        NEW.kind IN ('root','layer'));
    INSERT INTO planning_version_states(version_id,record_id) VALUES(NEW.id,record_id);
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION attach_approval_checkpoint() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE dataset_id bigint; schedule_id bigint; parent_id bigint; record_id bigint;
BEGIN
    SELECT scenario.dataset_version_id,version.schedule_id,version.parent_id
      INTO STRICT dataset_id,schedule_id,parent_id
      FROM planning_versions version JOIN planning_scenarios scenario ON scenario.id=version.scenario_id
      WHERE version.id=NEW.version_id AND version.scenario_id=NEW.scenario_id;
    record_id := write_planning_version_state(NEW.version_id,dataset_id,schedule_id,parent_id,true);
    INSERT INTO planning_state_checkpoints(version_id,record_id,reason)
      VALUES(NEW.version_id,record_id,'approval');
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- Backfill before enabling hooks. Versions are inserted in parent-before-child order because
-- parent IDs are immutable and globally generated before child versions.
-- +goose StatementBegin
DO $$
DECLARE version record; record_id bigint; dataset_id bigint;
BEGIN
    FOR version IN SELECT id,scenario_id,parent_id,schedule_id,kind FROM planning_versions ORDER BY id LOOP
        SELECT dataset_version_id INTO STRICT dataset_id FROM planning_scenarios WHERE id=version.scenario_id;
        record_id := write_planning_version_state(version.id,dataset_id,version.schedule_id,version.parent_id,
            version.kind IN ('root','layer'));
        INSERT INTO planning_version_states(version_id,record_id) VALUES(version.id,record_id);
    END LOOP;
    FOR version IN SELECT approval.scenario_id,approval.version_id,planning_versions.schedule_id,planning_versions.parent_id
        FROM planning_approvals approval JOIN planning_versions ON planning_versions.id=approval.version_id
        ORDER BY approval.version_id LOOP
        SELECT dataset_version_id INTO STRICT dataset_id FROM planning_scenarios WHERE id=version.scenario_id;
        record_id := write_planning_version_state(version.version_id,dataset_id,version.schedule_id,version.parent_id,true);
        INSERT INTO planning_state_checkpoints(version_id,record_id,reason)
            VALUES(version.version_id,record_id,'approval');
    END LOOP;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER planning_version_state_after_insert AFTER INSERT ON planning_versions
    FOR EACH ROW EXECUTE FUNCTION attach_planning_version_state();
CREATE TRIGGER planning_approval_checkpoint_after_insert AFTER INSERT ON planning_approvals
    FOR EACH ROW EXECUTE FUNCTION attach_approval_checkpoint();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM planning_version_states) OR EXISTS (SELECT 1 FROM planning_state_checkpoints) THEN
        RAISE EXCEPTION 'cannot remove compact state history while versions reference it';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP TRIGGER planning_approval_checkpoint_after_insert ON planning_approvals;
DROP TRIGGER planning_version_state_after_insert ON planning_versions;
DROP TRIGGER planning_state_checkpoint_dataset_guard ON planning_state_checkpoints;
DROP TRIGGER planning_version_state_dataset_guard ON planning_version_states;
DROP FUNCTION validate_planning_state_dataset();
DROP FUNCTION attach_approval_checkpoint();
DROP FUNCTION attach_planning_version_state();
DROP FUNCTION write_planning_version_state(bigint,bigint,bigint,bigint,boolean);
DROP FUNCTION restore_planning_state(bigint);
DROP FUNCTION load_planning_schedule_state(bigint,bigint);
DROP TABLE planning_state_checkpoints,planning_version_states,planning_state_records;
