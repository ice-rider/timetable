import { useState } from 'react'
import {
  DEFAULT_WEIGHTS,
  normalizeCriterionWeight,
  type CriterionKey,
  type Weights,
} from '@/entities/weight-profile'
import { readLastPositive, writeLastPositive } from './lastPositive.ts'
import { makeRows, moveCriterion, sortRows, toWeights, type Row } from './rows.ts'

export function useWeightRows(weights: Weights, onChange: (weights: Weights) => void) {
  const [rows, setRows] = useState(() => makeRows(weights))
  const [dragKey, setDragKey] = useState<CriterionKey | null>(null)
  const [dragOverKey, setDragOverKey] = useState<CriterionKey | null>(null)
  const [lastPositive, setLastPositive] = useState<Partial<Record<CriterionKey, number>>>(() =>
    readLastPositive(),
  )
  const [live, setLive] = useState('')

  const ordered = sortRows(rows)
  const activeRows = ordered.filter((row) => row.weight > 0)
  const totalWeight = activeRows.reduce((sum, row) => sum + row.weight, 0)
  const equalHigh =
    activeRows.length >= 2 && new Set(activeRows.map((row) => row.weight)).size === 1

  function resetRows(weights: Weights) {
    setRows(makeRows(weights))
  }

  function commit(nextRows: Row[], message = '') {
    const sorted = sortRows(nextRows)
    setRows(sorted)
    onChange(toWeights(sorted))
    if (message) setLive(message)
  }

  function setWeight(key: CriterionKey, raw: number) {
    const value = normalizeCriterionWeight(key, raw)
    const next = rows.map((r) => (r.key === key ? { ...r, weight: value } : r))
    const lp = { ...lastPositive }
    if (value > 0) {
      lp[key] = value
      setLastPositive(lp)
      writeLastPositive(lp)
    }
    commit(next, `${key}: вес ${value}`)
  }

  function toggle(key: CriterionKey, checked: boolean) {
    const row = rows.find((r) => r.key === key)
    if (!row) return
    if (checked) {
      const restored = lastPositive[key] ?? DEFAULT_WEIGHTS[key] ?? 1
      const restoredWeight = Math.max(
        key === 'historical_preferences' ? 0.01 : 1,
        normalizeCriterionWeight(key, restored),
      )
      const lp = { ...lastPositive, [key]: restoredWeight }
      setLastPositive(lp)
      writeLastPositive(lp)
      commit(
        rows.map((r) => (r.key === key ? { ...r, weight: restoredWeight } : r)),
        `${key}: включён, вес ${restoredWeight}`,
      )
    } else {
      const lp = { ...lastPositive, [key]: row.weight > 0 ? row.weight : (lastPositive[key] ?? 1) }
      setLastPositive(lp)
      writeLastPositive(lp)
      commit(
        rows.map((r) => (r.key === key ? { ...r, weight: 0 } : r)),
        `${key}: выключен`,
      )
    }
  }

  function move(key: CriterionKey, delta: -1 | 1) {
    const sorted = sortRows(rows)
    const checked = sorted.filter((r) => r.weight > 0)
    const idx = checked.findIndex((r) => r.key === key)
    if (idx < 0) return
    const target = idx + delta
    if (target < 0 || target >= checked.length) return
    commit(moveCriterion(rows, key, target), `${key}: перемещён, вес обновлён`)
  }

  function onDragStart(key: CriterionKey) {
    setDragKey(key)
  }

  function onDrop(targetKey: CriterionKey) {
    if (!dragKey || dragKey === targetKey) return
    const sorted = sortRows(rows)
    const checked = sorted.filter((r) => r.weight > 0)
    const targetIdx = checked.findIndex((r) => r.key === targetKey)
    if (targetIdx < 0) return
    commit(moveCriterion(rows, dragKey, targetIdx), `${dragKey}: перемещён, вес обновлён`)
    clearDrag()
  }

  function clearDrag() {
    setDragKey(null)
    setDragOverKey(null)
  }

  return {
    ordered,
    activeCount: activeRows.length,
    totalWeight,
    equalHigh,
    live,
    dragKey,
    dragOverKey,
    setDragOverKey,
    onDragStart,
    onDrop,
    clearDrag,
    setWeight,
    toggle,
    move,
    resetRows,
  }
}
