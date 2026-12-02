# TripGo

HTTP-сервис поездок: создание, завершение, сохранение координат и получение маршрута. Данные хранятся в PostgreSQL. Фоновый сканер находит поездки с устаревшими координатами и через пул воркеров отправляет `REQUEST_POSITION` в Push Service.

## Запуск

Требования: Ubuntu/WSL 2, Go 1.27.1+, Make, gcc, Docker Desktop с интеграцией WSL и tripgoctl. Python 3 нужен для скрипта нагрузки.

```bash
git clone git@github.com:reybug/TripGo.git
cd TripGo
git switch homework/03
bash scripts/install-tools.sh
export PATH="$HOME/.local/bin:$PATH"
tripgoctl cluster start
tripgoctl environment start
tripgoctl connect
make migrate
make run
```

`tripgoctl` создаёт `.env` с адресами компонентов. Make загружает настройки из `.env.example` и `.env`. Адреса и пароли не нужно прописывать в коде.

Запросы выполняются из второго терминала. Остановка сервера — `Ctrl+C`: сканер останавливается, воркеры дорабатывают очередь в пределах `SHUTDOWN_TIMEOUT`. `tripgoctl cluster stop` удаляет кластер и его данные.

## Настройки

Полный список — в [.env.example](.env.example). Локальные значения задаются в `.env`.

| Переменная | Значение по умолчанию / источник |
|---|---|
| HTTP_ADDR | :8080 |
| DATABASE_URL | .env от tripgoctl |
| PUSH_HTTP_URL | .env от tripgoctl |
| OTEL_EXPORTER_OTLP_ENDPOINT | .env от tripgoctl |
| POSITION_CHECK_INTERVAL | 30s |
| POSITION_STALE_AFTER | 60s |
| POSITION_WORKERS | 4 |
| POSITION_QUEUE_SIZE | 100 |
| PUSH_REQUEST_TIMEOUT | 1s |
| SHUTDOWN_TIMEOUT | 10s |

`.env`, `.tripgo/`, бинарники и отчёты покрытия исключены из Git.

## API

| Метод | Путь | Действие |
|---|---|---|
| GET | /health, /ready | Проверка сервиса и подключения к базе |
| POST | /api/v1/trips | Создать поездку |
| GET | /api/v1/trips/{tripId} | Получить поездку |
| POST | /api/v1/trips/{tripId}/finish | Завершить поездку |
| POST | /api/v1/trips/{tripId}/positions | Сохранить координату |
| GET | /api/v1/trips/{tripId}/positions | Получить маршрут |

Контракт запросов и ответов: [OpenAPI](contracts/openapi/trip-service.openapi.yaml).

## Обработка координат

Координата и `last_position_at` сохраняются в одной транзакции. Поздно пришедшая старая точка не уменьшает время последней координаты. Маршрут сортируется по `recorded_at`, затем `id`.

Очередь на `container/heap` отдаёт приоритет самым давно молчащим поездкам. При переполнении отбрасываются более свежие задачи. Повторы исключаются на время ожидания и обработки; новая координата отменяет задачу. Число воркеров фиксировано, ожидание — через `sync.Cond`.

## Проверки

```bash
make lint
make test
make test-integration
make explain-stale
make generate
```

Интеграционные тесты требуют запущенного PostgreSQL и создают отдельные временные схемы. Тесты прошли с `-race -count=2`, покрытие domain/usecase — 98,9%. [EXPLAIN на 6000 поездках](docs/explain-stale.txt) подтверждает использование `trips_stale_active_idx`.

Трейсы доступны в Jaeger, метрики — в Grafana; адреса показывает `tripgoctl connect`.

Проверка нагрузки: 200 поездок, 4 воркера, очередь на 10 задач, задержка Push Service 5 секунд. [Очередь и воркеры](docs/screenshots/lab03-pool.png), [отброшенные задачи](docs/screenshots/lab03-dropped.png).
