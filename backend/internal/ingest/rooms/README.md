# Room catalogue parser

`Parse` accepts worksheets with a single header row and parses rows below it. It recognizes the
first row containing both a building and room-number header. Header matching is case-insensitive,
trims/collapses whitespace, treats `_` and `-` as spaces, and folds `ё` to `е`.

| Field | Russian header aliases | English aliases |
|---|---|---|
| Building | корпус, здание, номер корпуса | building |
| Number | кабинет, аудитория, номер кабинета, номер аудитории, ауд | room, room number |
| Type | тип, тип аудитории, тип кабинета, тип учебного помещения | type |
| Purpose | назначение, назначение аудитории | purpose |
| Status | состояние, статус, состояние аудитории | status |
| Capacity | вместимость, количество мест, мест | capacity |
| Responsible department | ответственное подразделение, подразделение, ответственная кафедра, кафедра | department |
| Equipment | оснащение, оборудование, оборудованность, обеспечение | equipment |

All source text is retained trimmed in `Room`. Status is additionally normalized to `available`,
`repair`, `unavailable`, or `unknown`; only `available` rows with a building, number, type and
positive integer capacity are eligible. Unknown/non-positive capacity and rooms in repair remain
in the result as ineligible rows with issues. Every duplicate `(building, room number)` row is
ineligible until reconciliation. Empty equipment means no equipment.

For the institutional catalogue, `Название` serves as the room identifier only when the same
header also contains `Тип учебного помещения`, a capacity column and a status column.
`Эксплуатируется` maps to `available` in both import and resource loading. A blank imported
status remains unknown, and so does a blank status on a manually created or legacy database row. A blank capacity is never given a default. Duplicate warnings
are per source row, not per distinct key; duplicates receive that warning instead of further
row-level field warnings.

Only an explicit operational status and a positive recorded capacity pass the resource
guard. Status must be verified at source; an estimated capacity in an older prototype or
a room inferred from a historical schedule is not a substitute. The room API can record
explicit status; changing other fields does not implicitly mark a room as available.
