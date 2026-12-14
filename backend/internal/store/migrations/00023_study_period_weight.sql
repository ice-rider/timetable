-- +goose Up
UPDATE weight_profiles
SET weights = weights || '{"study_period":1}'::jsonb
WHERE NOT (weights ? 'study_period');

-- +goose Down
UPDATE weight_profiles SET weights = weights - 'study_period';
