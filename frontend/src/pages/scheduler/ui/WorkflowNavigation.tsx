import type { WorkflowStep, WorkflowStepID } from '../model/workflowSteps.ts'

type Props = {
  activeStep: WorkflowStepID
  steps: WorkflowStep[]
  onNavigate: (step: WorkflowStepID) => void
}

export function WorkflowNavigation({ activeStep, steps, onNavigate }: Props) {
  return (
    <nav className="workflow-navigation" aria-label="Этапы планирования">
      <ol>
        {steps.map((step, index) => {
          const selected = activeStep === step.id
          const blocked = step.status === 'blocked' || Boolean(step.reason)
          return (
            <li key={step.id}>
              <button
                className={`workflow-step ${selected ? 'is-current' : ''} ${blocked ? 'is-blocked' : ''}`}
                type="button"
                aria-current={selected ? 'step' : undefined}
                aria-describedby={step.reason ? `workflow-reason-${step.id}` : undefined}
                onClick={() => onNavigate(step.id)}
              >
                <span className="workflow-step-number" aria-hidden="true">
                  {step.status === 'complete' ? '✓' : index + 1}
                </span>
                <span className="workflow-step-copy">
                  <strong>{step.label}</strong>
                  <span>{step.summary}</span>
                </span>
                <span className="workflow-step-status">
                  {selected
                    ? blocked
                      ? 'Недоступен'
                      : 'Сейчас'
                    : step.status === 'complete'
                      ? 'Готово'
                      : blocked
                        ? 'Закрыт'
                        : 'Доступен'}
                </span>
              </button>
              {step.reason && (
                <p className="workflow-step-reason" id={`workflow-reason-${step.id}`}>
                  {step.reason}
                </p>
              )}
            </li>
          )
        })}
      </ol>
    </nav>
  )
}
