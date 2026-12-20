import { useEffect, useMemo, useRef, useState } from 'react'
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
import { getPinnedGenerationPreview, pinGenerationPreview } from '@/entities/generation-job'
import { getScenarioDraft, rejectScenarioDraft } from '@/entities/schedule'
import { listWeightProfiles } from '@/entities/weight-profile'
import { useWeightProfiles, WeightProfileEditor } from '@/features/edit-weight-profile'
import { TeacherAvailability } from '@/features/teacher-availability/TeacherAvailability'
import { CourseTermsEditor } from '@/features/course-terms/CourseTermsEditor'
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
import { WORKFLOW_STEPS, type WorkflowStepID } from '../model/workflowSteps.ts'
import { WorkflowNavigation } from './WorkflowNavigation.tsx'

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

function positiveQueryID(value: string | null) {
  const numeric = Number(value)
  return value && /^[1-9]\d*$/.test(value) && Number.isSafeInteger(numeric) ? numeric : undefined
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
  const scenarioID =
    Number.isSafeInteger(scenarioIDParam) && scenarioIDParam > 0 ? scenarioIDParam : null
  const requestedProfileID = Number(searchParams.get('profile_id'))
  const requestedProfileIDValue =
    Number.isSafeInteger(requestedProfileID) && requestedProfileID > 0
      ? requestedProfileID
      : undefined
  const canManage = user.role === 'admin'
  const activeStep: WorkflowStepID = isWorkflowStep(routeStep) ? routeStep : 'upload'
  const [queuedDatasetFile, setQueuedDatasetFile] = useState<File>()
  const datasetDisclosureRef = useRef<HTMLDetailsElement>(null)
  const selectedScheduleParam = Number(searchParams.get('schedule_id'))
  const selectedScheduleID =
    Number.isSafeInteger(selectedScheduleParam) && selectedScheduleParam > 0
      ? selectedScheduleParam
      : null
  const requestedHistoryVersionID = positiveQueryID(searchParams.get('history_version_id'))
  const compareLeft = positiveQueryID(searchParams.get('compare_left'))
  const compareRight = positiveQueryID(searchParams.get('compare_right'))
  const previewJobID = searchParams.get('preview_job') ?? ''
  const previewRevision = searchParams.get('preview_revision') ?? ''
  const hasPinnedPreview =
    /^[0-9a-f]{32}$/.test(previewJobID) && /^[0-9a-f]{64}$/.test(previewRevision)
  const [advancing, setAdvancing] = useState(false)
  const advanceLock = useRef(false)
  const pendingSearch = useRef<{ fromKey: string; value: URLSearchParams } | null>(null)
  const [notice, setNotice] = useState('')
  const [noticeType, setNoticeType] = useState<'success' | 'error'>('error')
  const [starting, setStarting] = useState(false)
  const startLock = useRef(false)
  const createRequest = useRef<{ key: string; id: string } | null>(null)
  const headingRef = useRef<HTMLHeadingElement>(null)
  const previousStep = useRef(activeStep)

  function showProblem(message: string) {
    setNoticeType('error')
    setNotice(message)
  }

  const [roomCatalogRevision, setRoomCatalogRevision] = useState(0)

  const layerStateQuery = useQuery({
    queryKey: ['scenario-layers', scenarioID],
    queryFn: ({ signal }) => getScenarioLayers(scenarioID!, signal),
    enabled: scenarioID !== null,
    refetchInterval: (query) => (query.state.data?.active_job_id ? 1000 : false),
  })
  const generation = useGeneration(
    scenarioID,
    layerStateQuery.data?.active_job_id,
    layerStateQuery.data?.result_job_id,
  )
  const profiles = useWeightProfiles(updateProfileContext)
  const { job } = generation
  const currentJob = job.data
  const matchingJob = !scenarioID || currentJob?.scenario_id === scenarioID
  const busy = generation.busy && matchingJob
  const saved = useSavedSchedule(matchingJob ? currentJob : undefined, selectedScheduleID)
  const pinnedPreview = useQuery({
    queryKey: ['pinned-generation-preview', previewJobID, previewRevision],
    queryFn: ({ signal }) => getPinnedGenerationPreview(previewJobID, previewRevision, signal),
    enabled: hasPinnedPreview,
    staleTime: Infinity,
    retry: false,
  })
  const pinPreview = useMutation({
    mutationFn: ({ id, revision }: { id: string; revision: string }) =>
      pinGenerationPreview(id, revision),
    onSuccess: (preview) => {
      queryClient.setQueryData(
        ['pinned-generation-preview', preview.job_id, preview.best_revision],
        preview,
      )
      void queryClient.invalidateQueries({ queryKey: ['scenario-history', scenarioID] })
      openPinnedPreview(preview.job_id, preview.best_revision)
    },
    onError: () => {
      void job.refetch()
    },
  })
  const filters = useScheduleFilters()
  const {
    dataset,
    activeDatasetVersionID,
    activeDatasetVersionPending,
    activeDatasetVersionError,
    retryActiveDatasetVersion,
    hasImportedDataset,
    demoStatus,
    loadDemo,
    onImported,
  } = useWorkspaceDataset((message) => {
    generation.resetJob()
    setNoticeType('success')
    setNotice(message)
    const next = new URLSearchParams(location.search)
    next.delete('scenario_id')
    next.delete('profile_id')
    next.delete('schedule_id')
    next.delete('preview_job')
    next.delete('preview_revision')
    next.delete('history_version_id')
    next.delete('compare_left')
    next.delete('compare_right')
    setSearchParams(next, { replace: true })
    setRoomCatalogRevision((revision) => revision + 1)
  })

  const scenarioQuery = useQuery({
    queryKey: ['scenario', scenarioID],
    queryFn: ({ signal }) => getScenario(scenarioID!, signal),
    enabled: scenarioID !== null,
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

  const { editorProps, restoreProfile } = profiles
  useEffect(() => {
    const profileID = scenarioQuery.data?.weight_profile_id ?? requestedProfileIDValue
    if (
      profileID &&
      editorProps.profiles.some((profile) => profile.id === profileID) &&
      editorProps.selectedProfileId !== profileID
    ) {
      restoreProfile(profileID)
    }
  }, [editorProps, restoreProfile, requestedProfileIDValue, scenarioQuery.data?.weight_profile_id])

  useEffect(() => {
    if (currentJob?.scenario_id && scenarioID === null) {
      const next = new URLSearchParams(location.search)
      next.set('scenario_id', String(currentJob.scenario_id))
      navigate(
        { pathname: location.pathname, search: `?${next}`, hash: location.hash },
        { replace: true },
      )
    }
  }, [
    currentJob?.scenario_id,
    location.hash,
    location.pathname,
    location.search,
    navigate,
    scenarioID,
  ])

  useEffect(() => {
    if (scenarioQuery.data && requestedProfileIDValue !== scenarioQuery.data.weight_profile_id) {
      const next = new URLSearchParams(location.search)
      next.set('profile_id', String(scenarioQuery.data.weight_profile_id))
      navigate(
        { pathname: location.pathname, search: `?${next}`, hash: location.hash },
        { replace: true },
      )
    }
  }, [
    location.hash,
    location.pathname,
    location.search,
    navigate,
    requestedProfileIDValue,
    scenarioQuery.data,
  ])

  useEffect(() => {
    if (!isWorkflowStep(routeStep)) {
      navigate(`/make-timetable/upload${location.search}`, { replace: true })
    }
  }, [location.search, navigate, routeStep])

  const workflowSteps = useMemo(() => {
    const hasDataset = Boolean(dataset.data?.lessons)
    const datasetUnavailable = dataset.isError
      ? `Не удалось загрузить учебный набор: ${dataset.error.message}`
      : dataset.isPending
        ? 'Загружаем учебный набор…'
        : 'Сначала загрузите учебный набор.'
    const hasSchedule = Boolean(
      saved.schedules.data?.length || selectedScheduleID || hasPinnedPreview,
    )
    const currentLayer = layerStateQuery.data?.current_layer
    const layerIndex =
      currentLayer === 'full_time'
        ? 0
        : currentLayer === 'full_time_part_time'
          ? 1
          : currentLayer === 'all_forms'
            ? 2
            : 3
    const completedLayers = new Set(
      (versionsQuery.data ?? [])
        .filter((version) => version.kind === 'layer')
        .map((version) => version.layer)
        .filter(Boolean),
    )
    return WORKFLOW_STEPS.map((step) => {
      let status: 'ready' | 'current' | 'complete' | 'blocked' = 'ready'
      let reason: string | undefined
      if (
        step.id === 'upload' &&
        (hasImportedDataset ||
          (activeDatasetVersionID && !activeDatasetVersionPending && !activeDatasetVersionError))
      ) {
        status = 'complete'
      } else if (step.id === 'reconcile' && !hasDataset) {
        status = 'blocked'
        reason = datasetUnavailable
      } else if (step.id === 'settings' && !hasDataset) {
        status = 'blocked'
        reason = datasetUnavailable
      } else if (LAYER_BY_STEP[step.id]) {
        const targetLayer = LAYER_BY_STEP[step.id]!
        const targetIndex =
          targetLayer === 'full_time' ? 0 : targetLayer === 'full_time_part_time' ? 1 : 2
        if (!canManage) {
          status = 'blocked'
          reason = 'Запуск расчёта доступен только администратору.'
        } else if (scenarioID === null) {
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
          } else if (profilesQuery.isPending) {
            status = 'blocked'
            reason = 'Загружаем профили правил…'
          } else if (profilesQuery.isError) {
            status = 'blocked'
            reason = `Не удалось загрузить профили правил: ${profilesQuery.error.message}`
          } else if (
            !requestedProfileIDValue ||
            !profilesQuery.data?.some((profile) => profile.id === requestedProfileIDValue)
          ) {
            status = 'blocked'
            reason = 'Выберите сохранённый профиль правил на шаге «Правила».'
          }
        } else if (scenarioQuery.isError) {
          status = 'blocked'
          reason = `Сценарий недоступен: ${scenarioQuery.error.message}`
        } else if (
          scenarioQuery.data &&
          activeDatasetVersionID &&
          scenarioQuery.data.dataset_version_id !== activeDatasetVersionID
        ) {
          status = 'blocked'
          reason =
            'Сценарий создан для другой версии набора. Создайте новый сценарий после импорта.'
        } else if (layerStateQuery.isError) {
          status = 'blocked'
          reason = `Не удалось загрузить состояние сценария: ${layerStateQuery.error.message}`
        } else if (layerStateQuery.data) {
          const currentIndex = layerIndex
          if (targetIndex < currentIndex || completedLayers.has(targetLayer)) status = 'complete'
          else if (targetIndex > currentIndex) {
            status = 'blocked'
            reason = 'Сначала явно зафиксируйте предыдущий слой.'
          }
        } else {
          status = 'blocked'
          reason = 'Загружаем состояние сценария…'
        }
      } else if (step.id === 'review' && !hasSchedule) {
        status = 'blocked'
        reason = 'Проверка станет доступна после сохранения результата.'
      }
      if (step.id === activeStep) status = 'current'
      return { ...step, status, reason }
    })
  }, [
    activeStep,
    activeDatasetVersionError,
    activeDatasetVersionID,
    activeDatasetVersionPending,
    dataset.data?.lessons,
    dataset.error,
    dataset.isError,
    dataset.isPending,
    canManage,
    hasImportedDataset,
    hasPinnedPreview,
    selectedScheduleID,
    layerStateQuery.data,
    layerStateQuery.error,
    layerStateQuery.isError,
    profilesQuery.data,
    profilesQuery.error,
    profilesQuery.isError,
    profilesQuery.isPending,
    requestedProfileIDValue,
    saved.schedules.data?.length,
    scenarioID,
    scenarioQuery.data,
    scenarioQuery.error,
    scenarioQuery.isError,
    versionsQuery.data,
  ])

  function goToStep(step: WorkflowStepID) {
    // Router state may already have the new profile while the DOM still has
    // this render's old navigation handler. Carry the in-flight query forward.
    const search =
      pendingSearch.current?.fromKey === location.key
        ? `?${pendingSearch.current.value.toString()}`
        : location.search
    navigate({ pathname: `/make-timetable/${step}`, search })
  }

  function setSelectedScheduleID(scheduleID: number | null, open = false) {
    const next = new URLSearchParams(location.search)
    if (scheduleID) next.set('schedule_id', String(scheduleID))
    else next.delete('schedule_id')
    next.delete('preview_job')
    next.delete('preview_revision')
    next.delete('history_version_id')
    next.delete('compare_left')
    next.delete('compare_right')
    if (open) navigate({ pathname: '/make-timetable/review', search: `?${next.toString()}` })
    else setSearchParams(next, { replace: true })
  }

  function openPinnedPreview(id: string, revision: string) {
    const next = new URLSearchParams(location.search)
    next.delete('schedule_id')
    next.set('preview_job', id)
    next.set('preview_revision', revision)
    navigate({ pathname: '/make-timetable/review', search: `?${next.toString()}` })
  }

  function setScenarioContext(id: number, profileID: number, step: WorkflowStepID) {
    const next = new URLSearchParams(location.search)
    next.delete('schedule_id')
    next.delete('preview_job')
    next.delete('preview_revision')
    next.delete('history_version_id')
    next.delete('compare_left')
    next.delete('compare_right')
    next.set('scenario_id', String(id))
    if (profileID > 0) next.set('profile_id', String(profileID))
    else next.delete('profile_id')
    navigate({ pathname: `/make-timetable/${step}`, search: `?${next.toString()}` })
  }

  function updateProfileContext(profileID: number | null) {
    const next = new URLSearchParams(location.search)
    if (profileID && profileID > 0) next.set('profile_id', String(profileID))
    else next.delete('profile_id')
    if (next.toString() === searchParams.toString()) return

    pendingSearch.current = { fromKey: location.key, value: next }
    setSearchParams(next, { replace: true })
  }

  function beginNewScenario() {
    if (!canManage || starting || generation.busy || layerStateQuery.data?.active_job_id) return
    const next = new URLSearchParams(location.search)
    for (const key of [
      'scenario_id',
      'schedule_id',
      'preview_job',
      'preview_revision',
      'history_version_id',
      'compare_left',
      'compare_right',
    ])
      next.delete(key)
    setNotice('')
    const search = next.size ? `?${next}` : ''
    navigate({ pathname: '/make-timetable/settings', search })
  }

  function handleImported(counts: Parameters<typeof onImported>[0]) {
    onImported(counts)
    const next = new URLSearchParams(location.search)
    next.delete('scenario_id')
    next.delete('profile_id')
    next.delete('schedule_id')
    next.delete('preview_job')
    next.delete('preview_revision')
    next.delete('history_version_id')
    next.delete('compare_left')
    next.delete('compare_right')
    setSearchParams(next, { replace: true })
  }

  const activeStepIndex = WORKFLOW_STEPS.findIndex((step) => step.id === activeStep)
  const activeStepInfo = WORKFLOW_STEPS[activeStepIndex] ??
    WORKFLOW_STEPS[0] ?? {
      id: 'upload' as const,
      label: 'Загрузка',
      summary: 'Наборы и исходные книги',
    }
  const nextStep =
    WORKFLOW_STEPS[Math.min(WORKFLOW_STEPS.length - 1, activeStepIndex + 1)] ?? activeStepInfo
  const nextStepStatus = workflowSteps.find((step) => step.id === nextStep.id)
  const activeStepStatus = workflowSteps.find((step) => step.id === activeStep)

  const layerState = layerStateQuery.data
  const scenarioLayer =
    layerState?.current_layer !== 'complete' ? layerState?.current_layer : undefined
  const scenarioLayerStep = scenarioLayer ? STEP_BY_LAYER[scenarioLayer] : undefined
  const activeLayerForStep = LAYER_BY_STEP[activeStep]
  const scenarioJobMatches = Boolean(
    scenarioID && currentJob?.scenario_id === scenarioID && currentJob.layer === scenarioLayer,
  )
  const jobIsTerminal = currentJob?.status === 'completed' || currentJob?.status === 'cancelled'
  const layerHasResult = Boolean(scenarioJobMatches && jobIsTerminal && currentJob?.schedule_id)
  const layerHasRunningJob = Boolean(scenarioJobMatches && generation.busy)
  const scenarioWritable = Boolean(
    canManage &&
    scenarioQuery.data &&
    layerState &&
    !scenarioQuery.isError &&
    !layerStateQuery.isError &&
    activeDatasetVersionID === scenarioQuery.data.dataset_version_id &&
    !activeDatasetVersionPending &&
    !activeDatasetVersionError,
  )
  const canContinueLayer = Boolean(
    scenarioWritable && activeLayerForStep === scenarioLayer && layerHasResult,
  )
  const canAdvanceLayer = Boolean(
    scenarioWritable &&
    scenarioID &&
    scenarioLayer &&
    activeLayerForStep === scenarioLayer &&
    (layerState?.active_job_id || (scenarioJobMatches && jobIsTerminal && currentJob?.schedule_id)),
  )
  const generationFormVisible = Boolean(
    activeLayerForStep &&
    ((!scenarioID && activeStep === 'full-time') || activeLayerForStep === scenarioLayer),
  )
  useEffect(() => {
    const anchors = [
      '#dataset-editor',
      '#history-review',
      '#generation-settings',
      '#saved-schedules',
      '#missing-hours-panel',
    ]
    const target = anchors.includes(location.hash)
      ? document.getElementById(location.hash.slice(1))
      : null
    if (target && !target.closest('[hidden]')) {
      if (location.hash === '#dataset-editor' && datasetDisclosureRef.current)
        datasetDisclosureRef.current.open = true
      if (!target.hasAttribute('tabindex')) target.tabIndex = -1
      target.focus({ preventScroll: true })
      target.scrollIntoView?.({ block: 'start' })
    } else if (previousStep.current !== activeStep) headingRef.current?.focus()
    previousStep.current = activeStep
  }, [
    activeStep,
    generationFormVisible,
    hasPinnedPreview,
    historyQuery.isSuccess,
    location.hash,
    saved.schedule.data?.id,
  ])
  const generationStartLabel = !scenarioID
    ? 'Создать сценарий и начать V1'
    : `Начать слой · ${activeStepInfo.label}`
  const selectedProfileExists = Boolean(
    requestedProfileIDValue &&
    profilesQuery.data?.some((profile) => profile.id === requestedProfileIDValue),
  )
  const scenarioPrerequisitesReady = scenarioID
    ? Boolean(scenarioWritable && !layerStateQuery.isFetching)
    : Boolean(
        canManage &&
        activeDatasetVersionID &&
        !activeDatasetVersionPending &&
        !activeDatasetVersionError &&
        selectedProfileExists,
      )
  const generationAllowed = Boolean(
    scenarioPrerequisitesReady &&
    !layerHasResult &&
    !layerHasRunningJob &&
    !layerState?.active_job_id &&
    (activeStep === 'full-time' || activeLayerForStep === scenarioLayer),
  )
  const generationDisabledReason = !canManage
    ? 'Запуск расчёта доступен только администратору.'
    : layerHasResult
      ? 'Для сохранённого результата используйте «Продолжить текущий слой» или явно зафиксируйте переход.'
      : layerState?.active_job_id || layerHasRunningJob
        ? 'В этом сценарии уже выполняется задача.'
        : activeDatasetVersionPending
          ? 'Проверяем активную версию набора…'
          : activeDatasetVersionError
            ? `Не удалось проверить активный набор: ${activeDatasetVersionError}`
            : !activeDatasetVersionID
              ? 'Импортируйте набор, чтобы получить активную версию для сценария.'
              : scenarioID &&
                  scenarioQuery.data &&
                  scenarioQuery.data.dataset_version_id !== activeDatasetVersionID
                ? 'Сценарий создан для другой версии набора. Импортируйте данные и создайте новый сценарий.'
                : scenarioID && !scenarioQuery.data
                  ? 'Загружаем сценарий…'
                  : scenarioID && (!layerState || layerStateQuery.isFetching)
                    ? 'Загружаем состояние слоя…'
                    : !scenarioID && !selectedProfileExists
                      ? 'Выберите сохранённый профиль правил.'
                      : undefined
  const visibleScenarioJob =
    currentJob &&
    (!scenarioID ||
      (currentJob.scenario_id === scenarioID &&
        (!scenarioLayer || currentJob.layer === scenarioLayer)))
      ? currentJob
      : undefined

  async function start(settings: GenerationSettings) {
    if (!canManage || startLock.current) return
    startLock.current = true
    setStarting(true)
    setNotice('')
    let id = scenarioID
    try {
      let scenario = scenarioQuery.data
      const profileID = settings.profileId ?? scenario?.weight_profile_id
      if (!profileID) {
        showProblem('Сначала выберите и сохраните профиль правил.')
        return
      }
      if (activeDatasetVersionPending) {
        showProblem('Проверяем активную версию набора. Повторите запуск после загрузки состояния.')
        return
      }
      if (activeDatasetVersionError) {
        showProblem(`Не удалось подтвердить активный набор: ${activeDatasetVersionError}`)
        return
      }

      const name = settings.name.trim()
      if (!name) {
        showProblem('Введите название варианта.')
        return
      }

      if (id === null) {
        const datasetVersionID = activeDatasetVersionID
        if (!datasetVersionID) {
          showProblem(
            'Не найдена версия набора. Импортируйте набор через шаг «Загрузка» и повторите попытку.',
          )
          return
        }
        if (settings.profileId === null) {
          showProblem('Для нового сценария выберите сохранённый профиль правил.')
          return
        }
        // Repeat a lost create response with the same idempotency key rather than
        // leaving a duplicate scenario. A changed input is a new intent.
        const key = JSON.stringify([datasetVersionID, profileID, name])
        if (createRequest.current?.key !== key) {
          createRequest.current = {
            key,
            id:
              globalThis.crypto?.randomUUID?.() ??
              `workspace-${Date.now()}-${Math.random().toString(36).slice(2)}`,
          }
        }
        scenario = await createScenario({
          request_id: createRequest.current.id,
          name,
          dataset_version_id: datasetVersionID,
          weight_profile_id: profileID,
          seed: 1,
        })
        id = scenario.id
        createRequest.current = null
        queryClient.setQueryData(['scenario', id], scenario)
        setScenarioContext(id, profileID, 'full-time')
      }

      if (!scenario || scenario.id !== id) {
        showProblem('Загружаем сценарий. Повторите запуск через секунду.')
        return
      }
      if (activeDatasetVersionID && scenario.dataset_version_id !== activeDatasetVersionID) {
        showProblem(
          'Сценарий относится к другой версии учебного набора. Импортируйте актуальные данные и создайте новый сценарий.',
        )
        return
      }
      if (settings.profileId && settings.profileId !== scenario.weight_profile_id) {
        showProblem('Профиль сценария неизменяем. Для другого профиля создайте новый сценарий.')
        return
      }

      const state =
        layerStateQuery.data?.scenario_id === id
          ? layerStateQuery.data
          : await getScenarioLayers(id)
      queryClient.setQueryData(['scenario-layers', id], state)
      if (state.current_layer === 'complete') {
        showProblem(
          'Все три слоя этого сценария завершены. Создайте новый сценарий для ещё одного расчёта.',
        )
        return
      }
      if (state.active_job_id) {
        showProblem('В этом сценарии уже выполняется расчёт. Продолжите его на текущем шаге.')
        return
      }

      const layer = state.current_layer
      if (LAYER_BY_STEP[activeStep] && LAYER_BY_STEP[activeStep] !== layer) {
        const expectedStep = STEP_BY_LAYER[layer]
        showProblem(
          `Текущий этап сценария — «${WORKFLOW_STEPS.find((item) => item.id === expectedStep)?.label}». Перейдите к нему, чтобы начать расчёт.`,
        )
        goToStep(expectedStep)
        return
      }

      await generation.start.mutateAsync({
        ...settings,
        name,
        profileId: scenario.weight_profile_id,
        scenarioId: id,
        requestedLayer: layer,
      })
      setNotice('')
      setScenarioContext(id, scenario.weight_profile_id, STEP_BY_LAYER[layer])
      void queryClient.invalidateQueries({ queryKey: ['scenario-layers', id] })
    } catch (error) {
      showProblem(error instanceof Error ? error.message : String(error))
      // A transport error can follow a successful server claim. Recover the
      // active job before enabling another generation attempt.
      if (id) void queryClient.invalidateQueries({ queryKey: ['scenario-layers', id] })
    } finally {
      startLock.current = false
      setStarting(false)
    }
  }

  async function advanceLayer() {
    if (!scenarioID || !layerStateQuery.data || advanceLock.current) return
    advanceLock.current = true
    setAdvancing(true)
    try {
      const next = await advanceScenarioLayer(scenarioID, {
        revision: layerStateQuery.data.revision,
      })
      queryClient.setQueryData(['scenario-layers', scenarioID], next)
      void queryClient.invalidateQueries({ queryKey: ['scenario-versions', scenarioID] })
      void queryClient.invalidateQueries({ queryKey: ['scenario-history', scenarioID] })
      setNotice('')
      const profileID = scenarioQuery.data?.weight_profile_id ?? requestedProfileIDValue
      const destination =
        next.current_layer === 'complete' ? 'review' : STEP_BY_LAYER[next.current_layer]
      setScenarioContext(scenarioID, profileID ?? 0, destination)
    } catch (error) {
      showProblem(error instanceof Error ? error.message : String(error))
      void queryClient.invalidateQueries({ queryKey: ['scenario-layers', scenarioID] })
    } finally {
      advanceLock.current = false
      setAdvancing(false)
    }
  }

  const scenarioHistory = scenarioID && historyQuery.data && (
    <ScenarioHistory
      key={`${scenarioID}:${requestedHistoryVersionID ?? ''}`}
      versions={historyQuery.data}
      selectedVersionID={requestedHistoryVersionID}
      selectedScheduleID={selectedScheduleID}
      selectedPreviewVersionID={pinnedPreview.data?.version_id}
      onOpen={(id) => setSelectedScheduleID(id, true)}
      onOpenPreview={openPinnedPreview}
      restoreContext={
        layerState && draftQuery.isSuccess && !layerStateQuery.isFetching
          ? {
              scenarioID,
              revision: layerState.revision,
              parentScheduleID: layerState.parent_schedule_id,
              activeJob: Boolean(layerState.active_job_id) || generation.busy,
              hasDraft: Boolean(draftQuery.data.revision),
              datasetMatches:
                canManage &&
                !activeDatasetVersionError &&
                !activeDatasetVersionPending &&
                activeDatasetVersionID !== null &&
                activeDatasetVersionID === scenarioQuery.data?.dataset_version_id,
            }
          : undefined
      }
      onRestored={(result) => {
        setNoticeType('success')
        setNotice(
          `Версия №${result.restored_from_version_id} восстановлена как новая версия №${result.version_id}.`,
        )
        setSelectedScheduleID(result.schedule_id, true)
      }}
      onBranch={(scenario) => setScenarioContext(scenario.id, scenario.weight_profile_id, 'review')}
    />
  )

  const datasetEditorHref = `/make-timetable/upload${location.search}#dataset-editor`
  const savedQuery = new URLSearchParams(location.search)
  savedQuery.delete('preview_job')
  savedQuery.delete('preview_revision')
  const savedSearch = savedQuery.size ? `?${savedQuery}` : ''

  return (
    <div className="workspace">
      <WorkspaceHeader
        user={user}
        onLogout={onLogout}
        generationHref={`/make-timetable/${scenarioLayerStep ?? 'full-time'}${location.search}#generation-settings`}
        datasetEditorHref={datasetEditorHref}
        savedHref={`/make-timetable/review${savedSearch}#saved-schedules`}
        runsHref={scenarioID ? `/runs?scenario_id=${scenarioID}` : '/runs'}
      />
      {job.isError && (!scenarioID || !currentJob || currentJob.scenario_id === scenarioID) && (
        <div className="workflow-retry">
          <p className="error" role="alert">
            Не удалось восстановить задачу генерации: {job.error.message}
          </p>
          <button
            type="button"
            className="quiet-button"
            disabled={job.isFetching}
            onClick={() => void job.refetch()}
          >
            Повторить загрузку задачи
          </button>
        </div>
      )}
      {visibleScenarioJob && (
        <GenerationProgress
          currentJob={visibleScenarioJob}
          busy={busy}
          updatedAt={job.dataUpdatedAt}
          stopPending={advancing || generation.stop.isPending}
          stopError={generation.stop.error?.message}
          onStop={generation.stopAndSave}
          diagnosticsHref={
            visibleScenarioJob.schedule_id
              ? `/make-timetable/review?${new URLSearchParams({
                  ...(scenarioID ? { scenario_id: String(scenarioID) } : {}),
                  ...(requestedProfileIDValue
                    ? { profile_id: String(requestedProfileIDValue) }
                    : {}),
                  schedule_id: String(visibleScenarioJob.schedule_id),
                })}#missing-hours-panel`
              : undefined
          }
        />
      )}
      {busy &&
        activeLayerForStep &&
        (!visibleScenarioJob?.layer || visibleScenarioJob.layer === activeLayerForStep) &&
        !hasPinnedPreview &&
        visibleScenarioJob?.preview && (
          <SchedulePreview
            preview={visibleScenarioJob.preview}
            filters={filters}
            actions={
              visibleScenarioJob.scenario_id && visibleScenarioJob.best_revision ? (
                <button
                  type="button"
                  className="quiet-button"
                  disabled={pinPreview.isPending}
                  onClick={() =>
                    pinPreview.mutate({
                      id: visibleScenarioJob.id,
                      revision: visibleScenarioJob.best_revision!,
                    })
                  }
                >
                  {pinPreview.isPending ? 'Закрепляем…' : 'Открыть фиксированный предпросмотр'}
                </button>
              ) : undefined
            }
          />
        )}
      {pinPreview.error && (
        <p className="error" role="alert">
          Не удалось закрепить предпросмотр: {pinPreview.error.message}
        </p>
      )}
      <div className="workflow-shell">
        <WorkflowNavigation activeStep={activeStep} steps={workflowSteps} onNavigate={goToStep} />
        <section className="workflow-content" aria-labelledby="workflow-step-title">
          <header className="workflow-heading">
            <span className="eyebrow">ЭТАП ПЛАНИРОВАНИЯ</span>
            <h1 id="workflow-step-title" ref={headingRef} tabIndex={-1}>
              {activeStepInfo.label}
            </h1>
            <p className="muted">{activeStepInfo.summary}</p>
            {canManage && scenarioID && (
              <div className="workflow-retry">
                <button
                  type="button"
                  className="quiet-button"
                  disabled={starting || busy || advancing || Boolean(layerState?.active_job_id)}
                  onClick={beginNewScenario}
                >
                  Новый сценарий
                </button>
                <span className="muted">Текущий сценарий и его история сохранятся.</span>
              </div>
            )}
          </header>

          <div hidden={activeStep !== 'upload' && activeStep !== 'reconcile'}>
            <SourceImports
              onImported={handleImported}
              canManage={canManage}
              datasetEditorHref={datasetEditorHref}
              historyHref={`/make-timetable/reconcile${location.search}#history-review`}
              onOpenDataset={(file) => {
                setQueuedDatasetFile(file)
                if (activeStep !== 'upload' || location.hash !== '#dataset-editor') {
                  navigate(datasetEditorHref)
                } else if (datasetDisclosureRef.current) {
                  datasetDisclosureRef.current.open = true
                  datasetDisclosureRef.current.focus({ preventScroll: true })
                  datasetDisclosureRef.current.scrollIntoView?.({ block: 'start' })
                }
              }}
            />
          </div>

          <section className="workflow-stage" hidden={activeStep !== 'upload'}>
            <section className="generation-layout">
              <DatasetSummaryPanel
                dataset={dataset}
                demoStatus={demoStatus}
                loadDemo={loadDemo}
                busy={busy}
              />
            </section>
            <details id="dataset-editor" tabIndex={-1} ref={datasetDisclosureRef}>
              <summary>Редактировать набор вручную</summary>
              <DatasetEditor onImported={handleImported} queuedFile={queuedDatasetFile} />
            </details>
          </section>

          <div hidden={activeStep !== 'reconcile'}>
            <HistoryReview canManage={user.role === 'admin'} />
          </div>

          <div hidden={activeStep !== 'settings'}>
            <RoomDepartments key={`rooms-${roomCatalogRevision}`} />
            <TeacherAvailability key={`teachers-${roomCatalogRevision}`} />
            {canManage && (
              <CourseTermsEditor
                key={user.id}
                ownerID={user.id}
                datasetVersionID={activeDatasetVersionID}
                visible={activeStep === 'settings'}
                versionPending={activeDatasetVersionPending}
                versionError={activeDatasetVersionError}
                onRefreshVersion={() => void retryActiveDatasetVersion()}
              />
            )}
            <div className="panel workflow-note">
              <h2>Профиль правил</h2>
              <p className="muted">
                Профиль будет сохранён в сценарии и останется неизменным для всех трёх слоёв.
              </p>
              <p className="muted">Настройки кабинетов и доступности выше сохраняются отдельно.</p>
              {scenarioID && scenarioQuery.data ? (
                <p className="muted">
                  Текущий сценарий использует профиль «
                  {profilesQuery.data?.find(
                    (profile) => profile.id === scenarioQuery.data?.weight_profile_id,
                  )?.name ?? scenarioQuery.data.weight_profile_id}
                  ». Для другого профиля создайте новый сценарий.
                </p>
              ) : (
                <WeightProfileEditor {...profiles.editorProps} />
              )}
              {profilesQuery.isError && (
                <div className="workflow-retry">
                  <p className="error" role="alert">
                    Не удалось загрузить профили: {profilesQuery.error.message}
                  </p>
                  <button
                    type="button"
                    className="quiet-button"
                    disabled={profilesQuery.isFetching}
                    onClick={() => void profilesQuery.refetch()}
                  >
                    Повторить загрузку профилей
                  </button>
                </div>
              )}
              {profiles.saveError && <p className="error">{profiles.saveError.message}</p>}
              {profiles.removeError && <p className="error">{profiles.removeError.message}</p>}
            </div>
          </div>

          {activeLayerForStep && (
            <div className="workflow-layer-content">
              {scenarioID && scenarioQuery.data && layerState && (
                <section className="panel scenario-status" aria-label="Состояние сценария">
                  <div className="panel-heading">
                    <div>
                      <span className="eyebrow">СЦЕНАРИЙ · {scenarioQuery.data.id}</span>
                      <h2>{scenarioQuery.data.name}</h2>
                    </div>
                    <span className="data-status">
                      {layerState.current_layer === 'complete'
                        ? 'Завершён'
                        : `Текущий слой: ${layerState.current_layer}`}
                    </span>
                  </div>
                  <p className="muted">
                    Версия набора {scenarioQuery.data.dataset_version_id} · профиль правил{' '}
                    {scenarioQuery.data.weight_profile_id} · ревизия {layerState.revision}
                  </p>
                  {versionsQuery.data && versionsQuery.data.length > 0 && (
                    <details>
                      <summary>Версии сценария ({versionsQuery.data.length})</summary>
                      <ol>
                        {versionsQuery.data.map((version) => (
                          <li key={version.id}>
                            Версия {version.id}: {version.layer ?? version.kind}
                            {version.complete === false ? ' · неполная' : ''}
                            {version.warnings?.length ? ` · ${version.warnings.join('; ')}` : ''}
                          </li>
                        ))}
                      </ol>
                      {historyQuery.data && (
                        <VersionComparison scenarioID={scenarioID} versions={historyQuery.data} />
                      )}
                    </details>
                  )}
                  {scenarioHistory}
                </section>
              )}
              {scenarioID && scenarioQuery.isPending && (
                <p className="muted" role="status">
                  Загружаем сценарий…
                </p>
              )}
              {scenarioID && scenarioQuery.isError && (
                <div className="workflow-retry">
                  <p className="error" role="alert">
                    Не удалось открыть сценарий: {scenarioQuery.error.message}
                  </p>
                  <button
                    type="button"
                    className="quiet-button"
                    disabled={scenarioQuery.isFetching}
                    onClick={() => void scenarioQuery.refetch()}
                  >
                    Повторить загрузку сценария
                  </button>
                </div>
              )}
              {scenarioID && layerStateQuery.isPending && (
                <p className="muted" role="status">
                  Загружаем состояние слоя…
                </p>
              )}
              {scenarioID && layerStateQuery.isError && (
                <div className="workflow-retry">
                  <p className="error" role="alert">
                    Не удалось загрузить состояние слоя: {layerStateQuery.error.message}
                  </p>
                  <button
                    type="button"
                    className="quiet-button"
                    disabled={layerStateQuery.isFetching}
                    onClick={() => void layerStateQuery.refetch()}
                  >
                    Повторить загрузку состояния слоя
                  </button>
                </div>
              )}
              {scenarioID &&
                scenarioQuery.data &&
                activeDatasetVersionID &&
                scenarioQuery.data.dataset_version_id !== activeDatasetVersionID && (
                  <p className="warning" role="status">
                    Сценарий использует версию набора {scenarioQuery.data.dataset_version_id}, а
                    активна версия {activeDatasetVersionID}. Создайте новый сценарий после импорта.
                  </p>
                )}
              {scenarioID && draftQuery.data?.revision && draftQuery.data.stale && (
                <section className="panel scenario-status" role="alert">
                  <h2>Черновик относится к неактивной версии набора</h2>
                  <p className="muted">
                    Черновик {draftQuery.data.revision} сохранён для расписания{' '}
                    {draftQuery.data.base_schedule_id}. Его нельзя применить к текущему набору. Он
                    останется доступен, пока вы явно не отклоните его.
                  </p>
                  <button
                    className="quiet-button"
                    type="button"
                    disabled={rejectDraft.isPending}
                    onClick={() => rejectDraft.mutate()}
                  >
                    {rejectDraft.isPending ? 'Отклоняем…' : 'Отклонить устаревший черновик'}
                  </button>
                  {rejectDraft.error && (
                    <p className="error">
                      Не удалось отклонить черновик: {rejectDraft.error.message}
                    </p>
                  )}
                </section>
              )}
              {activeLayerForStep && scenarioLayer && activeLayerForStep !== scenarioLayer && (
                <p className="warning" role="status">
                  Сейчас доступен слой «
                  {WORKFLOW_STEPS.find((item) => item.id === scenarioLayerStep)?.label}». Сначала
                  явно зафиксируйте предыдущий слой.
                </p>
              )}
              {activeLayerForStep && !scenarioID && activeStep === 'full-time' && (
                <p className="muted">
                  Первый запуск создаст сценарий для активной версии набора и выбранного
                  сохранённого профиля.
                </p>
              )}
              {activeLayerForStep && !scenarioID && activeStep !== 'full-time' && (
                <p className="warning" role="status">
                  Сначала создайте сценарий и сохраните предыдущие слои.
                </p>
              )}
              {activeLayerForStep && layerState?.active_job_id && !scenarioJobMatches && (
                <p className="muted" role="status">
                  Подключаемся к задаче {layerState.active_job_id}…
                </p>
              )}
              {canContinueLayer && (
                <button
                  className="quiet-button"
                  type="button"
                  disabled={advancing || generation.continueCurrent.isPending}
                  onClick={() => generation.continueCurrent.mutate()}
                >
                  {generation.continueCurrent.isPending
                    ? 'Продолжаем…'
                    : 'Продолжить текущий слой · 30 секунд'}
                </button>
              )}
              {generation.continueCurrent.error && (
                <p className="error" role="alert">
                  Не удалось продолжить текущий слой: {generation.continueCurrent.error.message}
                </p>
              )}
              {canAdvanceLayer && (
                <div className="workflow-advance">
                  {currentJob?.result?.ready === false && (
                    <p className="warning" role="status">
                      Результат неполный. Остатки и предупреждения сохранятся в версии; переход
                      выполняется только по этой команде.
                    </p>
                  )}
                  <button
                    className="primary-button"
                    type="button"
                    disabled={
                      advancing || generation.stop.isPending || generation.continueCurrent.isPending
                    }
                    onClick={() => void advanceLayer()}
                  >
                    {advancing
                      ? 'Фиксируем слой…'
                      : layerState?.active_job_id
                        ? 'Остановить, сохранить слой и перейти дальше'
                        : 'Зафиксировать слой и перейти дальше'}
                  </button>
                </div>
              )}
            </div>
          )}

          <div hidden={!generationFormVisible}>
            <GenerationForm
              busy={busy}
              starting={starting || generation.start.isPending}
              lessonCount={dataset.data?.lessons}
              canLoadDemo={canManage && Boolean(demoStatus.data?.enabled)}
              initialProfileId={requestedProfileIDValue}
              scenarioProfileId={scenarioQuery.data?.weight_profile_id}
              allowStart={generationAllowed}
              startDisabledReason={generationDisabledReason}
              startLabel={generationStartLabel}
              profiles={profiles}
              onStart={start}
            />
          </div>

          {activeStep === 'review' && (
            <>
              {hasPinnedPreview ? (
                <>
                  <button
                    type="button"
                    className="quiet-button"
                    onClick={() => setSelectedScheduleID(null)}
                  >
                    К сохранённым расписаниям
                  </button>
                  {pinnedPreview.isPending && (
                    <p role="status">Загружаем закреплённый предпросмотр…</p>
                  )}
                  {pinnedPreview.isError && (
                    <p role="alert" className="error">
                      Не удалось открыть предпросмотр: {pinnedPreview.error.message}
                    </p>
                  )}
                  {pinnedPreview.data && (
                    <SchedulePreview
                      preview={pinnedPreview.data.preview}
                      versionID={pinnedPreview.data.version_id}
                      filters={filters}
                    />
                  )}
                </>
              ) : (
                <SavedSchedule
                  {...saved}
                  filters={filters}
                  onSelect={setSelectedScheduleID}
                  canEdit={canManage}
                  scenarioID={scenarioID ?? undefined}
                  layerRevision={layerState?.revision}
                  draftEnabled={Boolean(
                    scenarioID &&
                    saved.scheduleID &&
                    !layerState?.active_job_id &&
                    saved.scheduleID === layerState?.parent_schedule_id,
                  )}
                />
              )}
              {scenarioHistory}
              {scenarioID && historyQuery.isError && (
                <p className="error" role="alert">
                  Не удалось загрузить историю: {historyQuery.error.message}
                </p>
              )}
              {scenarioID && historyQuery.data && (
                <VersionComparison
                  key={`${scenarioID}:${compareLeft ?? ''}:${compareRight ?? ''}`}
                  scenarioID={scenarioID}
                  versions={historyQuery.data}
                  initialLeft={compareLeft}
                  initialRight={compareRight}
                />
              )}
            </>
          )}

          {notice && (
            <p
              className={noticeType === 'success' ? 'success-message' : 'error'}
              role={noticeType === 'error' ? 'alert' : 'status'}
            >
              {notice}
            </p>
          )}
          {activeDatasetVersionError && activeLayerForStep && (
            <button
              type="button"
              className="quiet-button"
              disabled={activeDatasetVersionPending}
              onClick={() => void retryActiveDatasetVersion()}
            >
              Повторить проверку активного набора
            </button>
          )}
          {activeStepStatus?.reason && (
            <p className="warning workflow-block-reason" role="status">
              {activeStepStatus.reason}
            </p>
          )}

          <div className="workflow-footer">
            <button
              className="quiet-button"
              type="button"
              disabled={activeStepIndex === 0}
              onClick={() =>
                goToStep(WORKFLOW_STEPS[Math.max(0, activeStepIndex - 1)]?.id ?? activeStepInfo.id)
              }
            >
              Назад
            </button>
            <button
              className="primary-button"
              type="button"
              disabled={activeStepIndex === WORKFLOW_STEPS.length - 1}
              aria-describedby={
                nextStepStatus?.reason ? `workflow-reason-${nextStep.id}` : undefined
              }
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
