# Timetable 0.2

Self-hosted system for **automatic generation and editing of university timetables**.

The system builds a schedule that satisfies hard constraints and improves it against weighted soft criteria. The web workspace supports scenario-based generation, an attempt journal, review and manual edits. An opt-in local MCP endpoint lets a separate agent account read the scheduling domain and work on its own versioned scenarios.

## Быстрый запуск на Linux

Нужны Docker с командой `docker compose` и OpenSSL. Из корня распакованного проекта:

```bash
bash scripts/start-local.sh
```

Скрипт один раз создаст закрытый файл `deploy/.env.pilot` с индивидуальными паролями,
соберёт образы и выведет локальный адрес. По умолчанию это
<http://127.0.0.1:8080/make-timetable>, логин `pilot-admin`; пароль лежит в
`ADMIN_PASSWORD` созданного файла. Повторный запуск не меняет пароли и не стирает
расписания. При занятых портах сначала запустите `bash scripts/start-local.sh --prepare`,
измените `WEB_PORT` или `POSTGRES_PORT` в этом файле и повторите без аргументов.
Демоданные загружаются отдельно, только в пустой тестовый стенд.

- [Доработки, предыдущие результаты и план совместной приёмки](docs/dev/release-notes-pilot.md)
- [Загрузка, перенос занятий и диагностика недобора в 0.2](docs/dev/dispatcher-ui-polish.md)
- [Внешнее расписание ОФП и ВУЦ, проверка фонда аудиторий](docs/dev/external-source-reservations.md)
- [Руководство диспетчера: проверка, резервная копия и восстановление](docs/dev/dispatcher-pilot.md)
- [Воспроизводимые измерения производительности](docs/dev/semester-performance.md)
- [Изолированная приёмка полной нагрузки](docs/dev/full-load-acceptance.md)
- [Подключение MCP, отдельные аккаунты и журнал запусков](docs/dev/mcp-and-runs.md)
- [Три сетевых проверки MCP-переносов и правила приоритета](docs/dev/mcp-preferences-check.md)

## Stack

| Layer | Technology |
|---|---|
| Solver | Go — DSatur + backtracking (feasibility), Simulated Annealing / Tabu Search (optimization), multi-start + island model + successive halving |
| API | Go, REST + WebSocket |
| Frontend | React + TypeScript |
| Storage | PostgreSQL (EXCLUDE constraints, transactional checkpoints) |
| Deployment | docker compose (local server / VPS) |

## Documentation

- [Problem research: constraints, requirements](docs/timetabling-problem-research.md) (RU)
- [Algorithms and architecture design](docs/timetabling-algorithms-architecture.md) (RU)

## Status

Early development. Planning and progress: [project board](https://github.com/orgs/istu-pro-dev/projects/1).

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE)

[Принятая эвристика первого черновика: запуск и сравнение](docs/dev/semester-first-draft-ab.md)
