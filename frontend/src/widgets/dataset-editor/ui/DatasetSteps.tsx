import type { PortableDataset } from '@/entities/dataset'
import { SECTIONS, sectionCount, type SectionID } from '../model/sections.ts'

export function DatasetSteps({
  dataset,
  section,
  setSection,
}: {
  dataset: PortableDataset
  section: SectionID
  setSection: (section: SectionID) => void
}) {
  return (
    <nav className="dataset-steps" aria-label="Разделы исходных данных">
      {SECTIONS.map((entry) => (
        <button
          key={entry.id}
          className={`dataset-step ${section === entry.id ? 'active' : ''}`}
          aria-current={section === entry.id ? 'step' : undefined}
          onClick={() => setSection(entry.id)}
        >
          <span className="step-number">{entry.icon}</span>
          <span>{entry.label}</span>
          <b>{sectionCount(dataset, entry.id)}</b>
        </button>
      ))}
    </nav>
  )
}
