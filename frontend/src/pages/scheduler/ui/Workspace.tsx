import { useEffect, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useLocation, useNavigate, useParams, useSearchParams } from 'react-router'
import type { User } from '@/entities/session'
import {
  advanceScenarioLayer,
  createScenario,
  getScenario,
  getScenarioLayers,
  listScenarioHistory,
  listScenarioVersions,
  type ScenarioLayer,
} from '@/entities/scenario'
import { getScenarioDraft, rejectScenarioDraft } from '@/entities/schedule'
import { listWeightProfiles } from '@/entities/weight-profile'
import { useWeightProfiles, WeightProfileEditor } from '@/features/edit-weight-profile'
import { TeacherAvailability } from '@/features/teacher-availability/TeacherAvailability'
import { RoomDepartments } from '@/features/room-departments/RoomDepartments'
import { SourceImports } from '@/features/source-import/SourceImports'
import { HistoryReview } from '@/features/history-review/HistoryReview'
import { DatasetEditor } from '@/widgets/dataset-editor'
import { useGeneration, type GenerationSettings } from '../model/useGeneration.ts'
import { useSavedSchedule } from '../model/useSavedSchedule.ts'
import { useScheduleFilters } from '../model/useScheduleFilters.ts'
import { useWorkspaceDataset } from '../model/useWorkspaceDataset.ts'
import { DatasetSummaryPanel } from './DatasetSummaryPanel.tsx'
import { GenerationForm } from './GenerationForm.tsx'
import { GenerationProgress } from './GenerationProgress.tsx'
import { SavedSchedule } from './SavedSchedule.tsx'
import { VersionComparison } from './VersionComparison.tsx'
import { ScenarioHistory } from './ScenarioHistory.tsx'
import { SchedulePreview } from './SchedulePreview.tsx'
import { WorkspaceHeader } from './WorkspaceHeader.tsx'
import { WORKFLOW_STEPS, WorkflowNavigation, type WorkflowStepID } from './WorkflowNavigation.tsx'

const VALID_STEPS = new Set<WorkflowStepID>(WORKFLOW_STEPS.map((step) => step.id))
const STEP_BY_LAYER: Record<ScenarioLayer, WorkflowStepID> = {
  full_time: 'full-time',
  full_time_part_time: 'part-time',
  all_forms: 'distance',
}
const LAYER_BY_STEP: Partial<Record<WorkflowStepID, ScenarioLayer>> = {
  'full-time': 'full_time',
  'part-time': 'full_time_part_time',
  distance: 'all_forms',
}

function isWorkflowStep(value: string | undefined): value is WorkflowStepID {
  return Boolean(value && VALID_STEPS.has(value as WorkflowStepID))
}

export function Workspace({ user, onLogout }: { user: User; onLogout: () => void }) {
  const { step: routeStep } = useParams()
  const navigate = useNavigate()
  const location = useLocation()
  const [searchParams, setSearchParams] = useSearchParams()
  const queryClient = useQueryClient()
  const scenarioIDParam = Number(searchParams.get('scenario_id'))
  const scenarioID = Number.isSafeInteger(scenarioIDParam) && scenarioIDParam > 0 ? scenarioIDParam : null
  const requestedProfileID = Number(searchParams.get('profile_id'))
  const requestedProfileIDValue = Number.isSafeInteger(requestedProfileID) && requestedProfileID > 0 ? requestedProfileID : undefined
  const activeStep: WorkflowStepID = isWorkflowStep(routeStep) ? routeStep : 'upload'
  const [selectedScheduleID, setSelectedScheduleID] = useState<number | null>(null)
  const [notice, setNotice] = useState('')
  const [roomCatalogRevision, setRoomCatalogRevision] = useState(0)
  const generation = useGeneration(() => setSelectedScheduleID(null))
  const profiles = useWeightProfiles()
  const { job, busy } = generation
  const currentJob = job.data
  const saved = useSavedSchedule(currentJob, selectedScheduleID)
  const filters = useScheduleFilters()
  const {
    dataset,
    activeDatasetVersionID,
    activeDatasetVersionPending,
    activeDatasetVersionError,
    hasImportedDataset,
    demoStatus,
    loadDemo,
    onImported,
  } = useWorkspaceDataset((message) => {
    generation.resetJob()
    setSelectedScheduleID(null)
    setNotice(message)
    const next = new URLSearchParams(location.search)
    next.delete('scenario_id')
    next.delete('profile_id')
    setSearchParams(next, { replace: true })
    setRoomCatalogRevision((revision) => revision + 1)
  })

  const scenarioQuery = useQuery({
    queryKey: ['scenario', scenarioID],
    queryFn: ({ signal }) => getScenario(scenarioID!, signal),
    enabled: scenarioID !== null,
  })
  const layerStateQuery = useQuery({
    queryKey: ['scenario-layers', scenarioID],
    queryFn: ({ signal }) => getScenarioLayers(scenarioID!, signal),
    enabled: scenarioID !== null,
    refetchInterval: (query) => query.state.data?.active_job_id ? 1000 : false,
  })
  const draftQuery = useQuery({
    queryKey: ['scenario-draft', scenarioID],
    queryFn: ({ signal }) => getScenarioDraft(scenarioID!, signal),
    enabled: scenarioID !== null,
  })
  const rejectDraft = useMutation({
    mutationFn: () => rejectScenarioDraft(scenarioID!, draftQuery.data!.revision),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['scenario-draft', scenarioID] })
      void queryClient.invalidateQueries({ queryKey: ['scenario-layers', scenarioID] })
    },
  })
  const versionsQuery = useQuery({
    queryKey: ['scenario-versions', scenarioID],
    queryFn: ({ signal }) => listScenarioVersions(scenarioID!, signal),
    enabled: scenarioID !== null,
  })
  const historyQuery = useQuery({
    queryKey: ['scenario-history', scenarioID],
    queryFn: ({ signal }) => listScenarioHistory(scenarioID!, signal),
    enabled: scenarioID !== null,
  })
  const profilesQuery = useQuery({
    queryKey: ['weight-profiles'],
    queryFn: ({ signal }) => listWeightProfiles(signal),
  })

  useEffect(() => {
    const profileID = scenarioQuery.data?.weight_profile_id ?? requestedProfileIDValue
    if (
      profileID &&
      profiles.editorProps.profiles.some((profile) => profile.id === profileID) &&
      profiles.editorProps.selectedProfileId !== profileID
    ) {
      profiles.editorProps.onSelectProfile(profileID)
    }
  }, [profiles.editorProps, requestedProfileIDValue, scenarioQuery.data?.weight_profile_id])

  useEffect(() => {
    if (currentJob?.scenario_id && scenarioID === null) {
      const next = new URLSearchParams(location.search)
      next.set('scenario_id', String(currentJob.scenario_id))
      setSearchParams(next, { replace: true })
      return
    }
    if (scenarioID !== null && currentJob && currentJob.scenario_id !== scenarioID) {
      generation.resetJob()
    }
  }, [currentJob, generation, location.search, scenarioID, setSearchParams])

  useEffect(() => {
    if (scenarioQuery.data && requestedProfileIDValue !== scenarioQuery.data.weight_profile_id) {
      const next = new URLSearchParams(location.search)
      next.set('profile_id', String(scenarioQuery.data.weight_profile_id))
      setSearchParams(next, { replace: true })
    }
  }, [location.search, requestedProfileIDValue, scenarioQuery.data, setSearchParams])

  useEffect(() => {
    if (!isWorkflowStep(routeStep)) {
      navigate(`/make-timetable/upload${location.search}`, { replace: true })
    }
  }, [location.search, navigate, routeStep])

  const workflowSteps = useMemo(() => {
    const hasDataset = Boolean(dataset.data?.lessons)
    const hasSchedule = Boolean(saved.schedules.data?.length)
    const currentLayer = layerStateQuery.data?.current_layer
    const layerIndex = currentLayer === 'full_time' ? 0 : currentLayer === 'full_time_part_time' ? 1 : currentLayer === 'all_forms' ? 2 : 3
    const completedLayers = new Set((versionsQuery.data ?? []).map((version) => version.layer).filter(Boolean))
    return WORKFLOW_STEPS.map((step) => {
      let status: 'ready' | 'current' | 'complete' | 'blocked' = 'ready'
      let reason: string | undefined
      if (step.id === 'upload' && (hasImportedDataset || (activeDatasetVersionID && !activeDatasetVersionPending && !activeDatasetVersionError))) {
        status = 'complete'
      } else if (step.id === 'reconcile' && !hasDataset) {
        status = 'blocked'
        reason = 'Сначала загрузите учебный набор.'
      } else if (step.id === 'settings' && !hasDataset) {
        status = 'blocked'
        reason = 'Настройки станут доступны после загрузки учебного набора.'
      } else if (LAYER_BY_STEP[step.id]) {
        const targetLayer = LAYER_BY_STEP[step.id]!
        const targetIndex = targetLayer === 'full_time' ? 0 : targetLayer === 'full_time_part_time' ? 1 : 2
        if (scenarioID === null) {
          if (targetIndex > 0) {
            status = 'blocked'
            reason = 'Сначала создайте сценарий и сохраните первый слой.'
          } else if (activeDatasetVersionPending) {
            status = 'blocked'
            reason = 'Проверяем активную версию набора…'
          } else if (activeDatasetVersionError) {
            status = 'blocked'
            reason = `Не удалось подтвердить активный набор: ${activeDatasetVersionError}`
          } else if (!activeDatasetVersionID) {
            status = 'blocked'
            reason = 'Активная версия набора не найдена. Сначала загрузите набор через эту систему.'
          } else if (profilesQuery.isError) {
            status = 'blocked'
            reason = `Не удалось загрузить профили правил: ${profilesQuery.error.message}`
          } else if (!requestedProfileIDValue || !profilesQuery.data?.some((profile) => profile.id === requestedProfileIDValue)) {
            status = 'blocked'
            reason = 'Выберите сохранённый профиль правил на шаге «Правила».'
          }
        } else if (scenarioQuery.isError) {
          status = 'blocked'
          reason = `Сценарий недоступен: ${scenarioQuery.error.message}`
        } else if (scenarioQuery.data && activeDatasetVersionID && scenarioQuery.data.dataset_version_id !== activeDatasetVersionID) {
          status = 'blocked'
          reason = 'Сценарий создан для другой версии набора. Создайте новый сценарий после импорта.'
        } else if (layerStateQuery.data) {
          const currentIndex = layerIndex
          if (targetIndex < currentIndex || completedLayers.has(targetLayer)) status = 'complete'
          else if (targetIndex > currentIndex) {
            status = 'blocked'
            reason = 'Сначала явно зафиксируйте предыдущий слой.'
          }
        } else if (!layerStateQuery.isPending && layerStateQuery.isError) {
          status = 'blocked'
          reason = `Не удалось загрузить состояние сценария: ${layerStateQuery.error.message}`
        }
      } else if (step.id === 'review' && !hasSchedule) {
        status = 'blocked'
        reason = 'Проверка станет доступна после сохранения результата.'
      }
      if (step.id === activeStep) status = 'current'
      return { ...step, status, reason }
    })
  }, [activeStep, activeDatasetVersionError, activeDatasetVersionID,
    activeDatasetVersionPending, dataset.data?.lessons, hasImportedDataset,
    layerStateQuery.data, layerStateQuery.error, layerStateQuery.isError, layerStateQuery.isPending,
    profilesQuery.data, profilesQuery.error, profilesQuery.isError, requestedProfileIDValue,
    saved.schedules.data?.length, scenarioID, scenarioQuery.data, scenarioQuery.error,
    scenarioQuery.isError, versionsQuery.data])

  function goToStep(step: WorkflowStepID) {
    navigate({ pathname: `/make-timetable/${step}`, search: location.search })
  }

  function setScenarioContext(id: number, profileID: number, step: WorkflowStepID) {
    const next = new URLSearchParams(location.search)
    next.set('scenario_id', String(id))
    if (profileID > 0) next.set('profile_id', String(profileID))
    else next.delete('profile_id')
    navigate({ pathname: `/make-timetable/${step}`, search: `?${next.toString()}` })
  }

  function updateProfileContext(profileID: number | null) {
    const next = new URLSearchParams(location.search)
    if (profileID && profileID > 0) next.set('profile_id', String(profileID))
    else next.delete('profile_id')
    if (next.toString() !== searchParams.toString()) setSearchParams(next, { replace: true })
  }

  const profileEditorProps = {
    ...profiles.editorProps,
    onSelectProfile: (profileID: number | null) => {
      profiles.editorProps.onSelectProfile(profileID)
      updateProfileContext(profileID)
    },
  }

  function handleImported(counts: Parameters<typeof onImported>[0]) {
    onImported(counts)
    const next = new URLSearchParams(location.search)
    next.delete('scenario_id')
    next.delete('profile_id')
    setSearchParams(next, { replace: true })
  }

  const activeStepIndex = WORKFLOW_STEPS.findIndex((step) => step.id === activeStep)
  const activeStepInfo = WORKFLOW_STEPS[activeStepIndex] ?? WORKFLOW_STEPS[0] ?? {
    id: 'upload' as const,
    label: 'Загрузка',
    summary: 'Наборы и исходные книги',
  }
  const nextStep = WORKFLOW_STEPS[Math.min(WORKFLOW_STEPS.length - 1, activeStepIndex + 1)] ?? activeStepInfo
  const nextStepStatus = workflowSteps.find((step) => step.id === nextStep.id)
  const activeStepStatus = workflowSteps.find((step) => step.id === activeStep)

  const layerState = layerStateQuery.data
  const scenarioLayer = layerState?.current_layer !== 'complete' ? layerState?.current_layer : undefined
  const scenarioLayerStep = scenarioLayer ? STEP_BY_LAYER[scenarioLayer] : undefined
  const activeLayerForStep = LAYER_BY_STEP[activeStep]
  const scenarioJobMatches = Boolean(
    scenarioID && currentJob?.scenario_id === scenarioID && currentJob.layer === scenarioLayer,
  )
  const jobIsTerminal = currentJob?.status === 'completed' || currentJob?.status === 'cancelled'
  const canContinueLayer = Boolean(scenarioJobMatches && jobIsTerminal)
  const canAdvanceLayer = Boolean(
    scenarioID && scenarioLayer && activeLayerForStep === scenarioLayer &&
    (layerState?.active_job_id || (scenarioJobMatches && jobIsTerminal && currentJob?.schedule_id)),
  )
  const generationFormVisible = Boolean(
    activeLayerForStep && (
      (!scenarioID && activeStep === 'full-time') || activeLayerForStep === scenarioLayer
    ),
  )
  const generationStartLabel = !scenarioID
    ? 'Создать сценарий и начать V1'
    : `Начать слой · ${activeStepInfo.label}`
  const selectedProfileExists = Boolean(
    requestedProfileIDValue && profilesQuery.data?.some((profile) => profile.id === requestedProfileIDValue),
  )
  const scenarioPrerequisitesReady = scenarioID
    ? Boolean(scenarioQuery.data && layerState && activeDatasetVersionID === scenarioQuery.data.dataset_version_id && !activeDatasetVersionPending && !activeDatasetVersionError)
    : Boolean(activeDatasetVersionID && !activeDatasetVersionPending && !activeDatasetVersionError && selectedProfileExists)
  const generationAllowed = Boolean(
    scenarioPrerequisitesReady && !scenarioJobMatches && !layerState?.active_job_id &&
    (activeStep === 'full-time' || activeLayerForStep === scenarioLayer),
  )
  const generationDisabledReason = scenarioJobMatches
    ? 'Для сохранённого результата используйте «Продолжить текущий слой» или явно зафиксируйте переход.'
    : layerState?.active_job_id
      ? 'В этом сценарии уже выполняется задача.'
      : activeDatasetVersionPending
        ? 'Проверяем активную версию набора…'
        : activeDatasetVersionError
          ? `Не удалось проверить активный набор: ${activeDatasetVersionError}`
          : !activeDatasetVersionID
            ? 'Импортируйте набор, чтобы получить активную версию для сценария.'
            : scenarioID && scenarioQuery.data && scenarioQuery.data.dataset_version_id !== activeDatasetVersionID
              ? 'Сценарий создан для другой версии набора. Импортируйте данные и создайте новый сценарий.'
            : scenarioID && !scenarioQuery.data
              ? 'Загружаем сценарий…'
              : scenarioID && !layerState
                ? 'Загружаем состояние слоя…'
                : !scenarioID && !selectedProfileExists
                  ? 'Выберите сохранённый профиль правил.'
                  : undefined
  const visibleScenarioJob = currentJob && (!scenarioID || (
    currentJob.scenario_id === scenarioID && (!scenarioLayer || currentJob.layer === scenarioLayer)
  )) ? currentJob : undefined

  async function start(settings: GenerationSettings) {
    try {
      let scenario = scenarioQuery.data
      let id = scenarioID
      const profileID = settings.profileId ?? scenario?.weight_profile_id
      if (!profileID) {
        setNotice('Сначала выберите и сохраните профиль правил.')
        return
      }
      if (activeDatasetVersionPending) {
        setNotice('Проверяем активную версию набора. Повторите запуск после загрузки состояния.')
        return
      }
      if (activeDatasetVersionError) {
        setNotice(`Не удалось подтвердить активный набор: ${activeDatasetVersionError}`)
        return
      }

      if (id === null) {
        const datasetVersionID = activeDatasetVersionID
        if (!datasetVersionID) {
          setNotice('Не найдена версия набора. Импортируйте набор через шаг «Загрузка» и повторите попытку.')
          return
        }
        if (settings.profileId === null) {
          setNotice('Для нового сценария выберите сохранённый профиль правил.')
          return
        }
        scenario = await createScenario({
          request_id: typeof crypto !== 'undefined' && 'randomUUID' in crypto
            ? crypto.randomUUID()
            : `workspace-${Date.now()}-${Math.random().toString(36).slice(2)}`,
          name: settings.name,
          dataset_version_id: datasetVersionID,
          weight_profile_id: profileID,
          seed: 1,
        })
        id = scenario.id
        queryClient.setQueryData(['scenario', id], scenario)
        setScenarioContext(id, profileID, 'full-time')
      }

      if (!scenario || scenario.id !== id) {
        setNotice('Загружаем сценарий. Повторите запуск через секунду.')
        return
      }
      if (activeDatasetVersionID && scenario.dataset_version_id !== activeDatasetVersionID) {
        setNotice('Сценарий относится к другой версии учебного набора. Импортируйте актуальные данные и создайте новый сценарий.')
        return
      }
      if (settings.profileId && settings.profileId !== scenario.weight_profile_id) {
        setNotice('Профиль сценария неизменяем. Для другого профиля создайте новый сценарий.')
        return
      }

      const state = layerStateQuery.data?.scenario_id === id
        ? layerStateQuery.data
        : await getScenarioLayers(id)
      queryClient.setQueryData(['scenario-layers', id], state)
      if (state.current_layer === 'complete') {
        setNotice('Все три слоя этого сценария завершены. Создайте новый сценарий для ещё одного расчёта.')
        return
      }
      if (state.active_job_id) {
        setNotice('В этом сценарии уже выполняется расчёт. Продолжите его на текущем шаге.')
        return
      }

      const layer = state.current_layer
      if (LAYER_BY_STEP[activeStep] && LAYER_BY_STEP[activeStep] !== layer) {
        const expectedStep = STEP_BY_LAYER[layer]
        setNotice(`Текущий этап сценария — «${WORKFLOW_STEPS.find((item) => item.id === expectedStep)?.label}». Перейдите к нему, чтобы начать расчёт.`)
        goToStep(expectedStep)
        return
      }

      await generation.start.mutateAsync({
        ...settings,
        profileId: scenario.weight_profile_id,
        scenarioId: id,
        requestedLayer: layer,
      })
      setNotice('')
      setScenarioContext(id, scenario.weight_profile_id, STEP_BY_LAYER[layer])
      void queryClient.invalidateQueries({ queryKey: ['scenario-layers', id] })
    } catch (error) {
      setNotice(error instanceof Error ? error.message : String(error))
    }
  }

  async function advanceLayer() {
    if (!scenarioID || !layerStateQuery.data) return
    try {
      const next = await advanceScenarioLayer(scenarioID, { revision: layerStateQuery.data.revision })
      queryClient.setQueryData(['scenario-layers', scenarioID], next)
      void queryClient.invalidateQueries({ queryKey: ['scenario-versions', scenarioID] })
      setNotice('')
      const profileID = scenarioQuery.data?.weight_profile_id ?? requestedProfileIDValue
      const destination = next.current_layer === 'complete' ? 'review' : STEP_BY_LAYER[next.current_layer]
      setScenarioContext(scenarioID, profileID ?? 0, destination)
    } catch (error) {
      setNotice(error instanceof Error ? error.message : String(error))
      void queryClient.invalidateQueries({ queryKey: ['scenario-layers', scenarioID] })
    }
  }

  return (
    <div className="workspace">
      <WorkspaceHeader user={user} onLogout={onLogout} />
      {job.isError && (!scenarioID || !currentJob || currentJob.scenario_id === scenarioID) && (
        <p className="error">Не удалось восстановить задачу генерации: {job.error.message}</p>
      )}
      {visibleScenarioJob && (
        <GenerationProgress
          currentJob={visibleScenarioJob}
          busy={busy}
          updatedAt={job.dataUpdatedAt}
          stopPending={generation.stop.isPending}
          stopError={generation.stop.error?.message}
          onStop={generation.stopAndSave}
        />
      )}
      {busy && visibleScenarioJob?.preview && (
        <SchedulePreview preview={visibleScenarioJob.preview} filters={filters} />
      )}
      <div className="workflow-shell">
        <WorkflowNavigation activeStep={activeStep} steps={workflowSteps} onNavigate={goToStep} />
        <section className="workflow-content" aria-labelledby="workflow-step-title">
          <header className="workflow-heading">
            <span className="eyebrow">ЭТАП ПЛАНИРОВАНИЯ</span>
            <h1 id="workflow-step-title">{activeStepInfo.label}</h1>
            <p className="muted">{activeStepInfo.summary}</p>
          </header>

          <section className="workflow-stage" hidden={activeStep !== 'upload'}>
              <section className="generation-layout">
                <DatasetSummaryPanel
                  dataset={dataset}
                  demoStatus={demoStatus}
                  loadDemo={loadDemo}
                  busy={busy}
                />
              </section>
              <div id="dataset-editor"><DatasetEditor onImported={handleImported} /></div>
          </section>

          <div hidden={activeStep !== 'upload' && activeStep !== 'reconcile'}>
            <SourceImports onImported={handleImported} canManage={user.role === 'admin'} />
          </div>
          <div hidden={activeStep !== 'reconcile'}>
            <HistoryReview canManage={user.role === 'admin'} />
          </div>

          <div hidden={activeStep !== 'settings'}>
              <RoomDepartments key={roomCatalogRevision} />
              <TeacherAvailability key={roomCatalogRevision} />
              <div className="panel workflow-note">
                <h2>Профиль правил</h2>
                <p className="muted">Профиль будет сохранён в сценарии и останется неизменным для всех трёх слоёв.</p>
                <p className="muted">Настройки кабинетов и доступности выше сохраняются отдельно.</p>
                {scenarioID && scenarioQuery.data ? (
                  <p className="muted">Текущий сценарий использует профиль «{profilesQuery.data?.find((profile) => profile.id === scenarioQuery.data?.weight_profile_id)?.name ?? scenarioQuery.data.weight_profile_id}». Для другого профиля создайте новый сценарий.</p>
                ) : (
                  <WeightProfileEditor {...profileEditorProps} />
                )}
                {profilesQuery.isError && <p className="error">Не удалось загрузить профили: {profilesQuery.error.message}</p>}
                {profiles.saveError && <p className="error">{profiles.saveError.message}</p>}
                {profiles.removeError && <p className="error">{profiles.removeError.message}</p>}
              </div>
          </div>

          {activeLayerForStep && (
            <div className="workflow-layer-content">
              {scenarioID && scenarioQuery.data && layerState && (
                <section className="panel scenario-status" aria-label="Состояние сценария">
                  <div className="panel-heading">
                    <div><span className="eyebrow">СЦЕНАРИЙ · {scenarioQuery.data.id}</span><h2>{scenarioQuery.data.name}</h2></div>
                    <span className="data-status">{layerState.current_layer === 'complete' ? 'Завершён' : `Текущий слой: ${layerState.current_layer}`}</span>
                  </div>
                  <p className="muted">Версия набора {scenarioQuery.data.dataset_version_id} · профиль правил {scenarioQuery.data.weight_profile_id} · ревизия {layerState.revision}</p>
                  {versionsQuery.data && versionsQuery.data.length > 0 && (
                    <details>
                      <summary>Версии сценария ({versionsQuery.data.length})</summary>
                      <ol>{versionsQuery.data.map((version) => (
                        <li key={version.id}>
                          Версия {version.id}: {version.layer ?? version.kind}
                          {version.complete === false ? ' · неполная' : ''}
                          {version.warnings?.length ? ` · ${version.warnings.join('; ')}` : ''}
                        </li>
                      ))}</ol>
                      {historyQuery.data && <VersionComparison scenarioID={scenarioID} versions={historyQuery.data} />}
                    </details>
                  )}
                  {historyQuery.data && <ScenarioHistory
                    scenarioID={scenarioID}
                    versions={historyQuery.data}
                    selectedScheduleID={selectedScheduleID}
                    onOpen={(scheduleID) => { setSelectedScheduleID(scheduleID); goToStep('review') }}
                    onBranch={(scenario) => setScenarioContext(scenario.id, scenario.weight_profile_id, 'review')}
                  />}
                </section>
              )}
              {scenarioID && scenarioQuery.isPending && <p className="muted" role="status">Загружаем сценарий…</p>}
              {scenarioID && scenarioQuery.isError && <p className="error">Не удалось открыть сценарий: {scenarioQuery.error.message}</p>}
              {scenarioID && layerStateQuery.isPending && <p className="muted" role="status">Загружаем состояние слоя…</p>}
              {scenarioID && layerStateQuery.isError && <p className="error">Не удалось загрузить состояние слоя: {layerStateQuery.error.message}</p>}
              {scenarioID && scenarioQuery.data && activeDatasetVersionID &&
                scenarioQuery.data.dataset_version_id !== activeDatasetVersionID && (
                  <p className="warning" role="status">Сценарий использует версию набора {scenarioQuery.data.dataset_version_id}, а активна версия {activeDatasetVersionID}. Создайте новый сценарий после импорта.</p>
                )}
              {scenarioID && draftQuery.data?.revision && draftQuery.data.stale && (
                <section className="panel scenario-status" role="alert">
                  <h2>Черновик относится к неактивной версии набора</h2>
                  <p className="muted">Черновик {draftQuery.data.revision} сохранён для расписания {draftQuery.data.base_schedule_id}. Его нельзя применить к текущему набору. Он останется доступен, пока вы явно не отклоните его.</p>
                  <button className="quiet-button" type="button" disabled={rejectDraft.isPending} onClick={() => rejectDraft.mutate()}>
                    {rejectDraft.isPending ? 'Отклоняем…' : 'Отклонить устаревший черновик'}
                  </button>
                  {rejectDraft.error && <p className="error">Не удалось отклонить черновик: {rejectDraft.error.message}</p>}
                </section>
              )}
              {activeLayerForStep && scenarioLayer && activeLayerForStep !== scenarioLayer && (
                <p className="warning" role="status">Сейчас доступен слой «{WORKFLOW_STEPS.find((item) => item.id === scenarioLayerStep)?.label}». Сначала явно зафиксируйте предыдущий слой.</p>
              )}
              {activeLayerForStep && !scenarioID && activeStep === 'full-time' && (
                <p className="muted">Первый запуск создаст сценарий для активной версии набора и выбранного сохранённого профиля.</p>
              )}
              {activeLayerForStep && !scenarioID && activeStep !== 'full-time' && (
                <p className="warning" role="status">Сначала создайте сценарий и сохраните предыдущие слои.</p>
              )}
              {activeLayerForStep && layerState?.active_job_id && !scenarioJobMatches && (
                <p className="muted" role="status">В сценарии уже работает задача {layerState.active_job_id}. Откройте эту же ссылку в той вкладке, где её запускали, или используйте явный переход дальше.</p>
              )}
              {canContinueLayer && (
                <button className="quiet-button" type="button" disabled={generation.continueCurrent.isPending} onClick={() => generation.continueCurrent.mutate()}>
                  {generation.continueCurrent.isPending ? 'Продолжаем…' : 'Продолжить текущий слой · 30 секунд'}
                </button>
              )}
              {generation.continueCurrent.error && <p className="error" role="alert">Не удалось продолжить текущий слой: {generation.continueCurrent.error.message}</p>}
              {canAdvanceLayer && (
                <div className="workflow-advance">
                  {currentJob?.result?.ready === false && <p className="warning" role="status">Результат неполный. Остатки и предупреждения сохранятся в версии; переход выполняется только по этой команде.</p>}
                  <button className="primary-button" type="button" onClick={() => void advanceLayer()}>
                    {layerState?.active_job_id ? 'Остановить, сохранить слой и перейти дальше' : 'Зафиксировать слой и перейти дальше'}
                  </button>
                </div>
              )}
              {notice && <p className="error" role="status">{notice}</p>}
            </div>
          )}

          <div hidden={!generationFormVisible}>
            <GenerationForm
              busy={busy}
              starting={generation.start.isPending}
              startError={generation.start.error?.message}
              lessonCount={dataset.data?.lessons}
              canLoadDemo={Boolean(demoStatus.data?.enabled)}
              notice={notice}
              initialProfileId={requestedProfileIDValue}
              scenarioProfileId={scenarioQuery.data?.weight_profile_id}
              allowStart={generationAllowed}
              startDisabledReason={generationDisabledReason}
              startLabel={generationStartLabel}
              profiles={profiles}
              onStart={start}
            />
          </div>

          <div hidden={activeStep !== 'review'}>
            <SavedSchedule
              {...saved}
              filters={filters}
              onSelect={setSelectedScheduleID}
              scenarioID={scenarioID ?? undefined}
              draftEnabled={Boolean(scenarioID && saved.scheduleID && saved.scheduleID === layerState?.parent_schedule_id)}
            />
          </div>

          {notice && !activeLayerForStep && <p className="error" role="status">{notice}</p>}
          {activeStepStatus?.reason && <p className="warning workflow-block-reason" role="status">{activeStepStatus.reason}</p>}

          <div className="workflow-footer">
            <button
              className="quiet-button"
              type="button"
              disabled={activeStepIndex === 0}
              onClick={() => goToStep(WORKFLOW_STEPS[Math.max(0, activeStepIndex - 1)]?.id ?? activeStepInfo.id)}
            >
              Назад
            </button>
            <button
              className="primary-button"
              type="button"
              disabled={activeStepIndex === WORKFLOW_STEPS.length - 1}
              title={nextStepStatus?.reason}
              onClick={() => goToStep(nextStep.id)}
            >
              Следующий этап
            </button>
          </div>
        </section>
      </div>
    </div>
  )
}
