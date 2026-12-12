# Room catalogue parser

`Parse` accepts worksheets with a single header row and parses rows below it. It recognizes the
first row containing both a building and room-number header. Header matching is case-insensitive,
trims/collapses whitespace, treats `_` and `-` as spaces, and folds `ё` to `е`.

| Field | Russian header aliases | English aliases |
|---|---|---|
| Building | корпус, здание, номер корпуса | building |
| Number | кабинет, аудитория, номер кабинета, номер аудитории, ауд | room, room number |
| Type | тип, тип аудитории, тип кабинета | type |
| Purpose | назначение, назначение аудитории | purpose |
| Status | состояние, статус, состояние аудитории | status |
| Capacity | вместимость, количество мест, мест | capacity |
| Responsible department | ответственное подразделение, подразделение, ответственная кафедра, кафедра | department |
| Equipment | оснащение, оборудование, оборудованность | equipment |

All source text is retained trimmed in `Room`. Status is additionally normalized to `available`,
`repair`, `unavailable`, or `unknown`; only `available` rows with a building, number, type and
positive integer capacity are eligible. Unknown/non-positive capacity and rooms in repair remain
in the result as ineligible rows with issues. Every duplicate `(building, room number)` row is
ineligible until reconciliation. Empty equipment means no equipment.
