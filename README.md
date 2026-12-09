# TripGo

Сервис поездок с HTTP и gRPC API, координатами, фоновым опросом водителей и событиями Kafka. Оба транспорта используют одни usecase. Push Service вызывается по gRPC; `PUSH_TRANSPORT=http` включает прежнюю HTTP-реализацию.

## Запуск

Ubuntu/WSL 2, Go 1.27.1+, Make, gcc, Docker Desktop с интеграцией WSL, tripgoctl и protoc. Go-плагины закреплены в go.mod; линтер устанавливается скриптом. Python 3 нужен установщику protoc и скрипту нагрузки.

```bash
git clone git@github.com:reybug/TripGo.git
cd TripGo
git switch homework/04
bash scripts/install-tools.sh
export PATH="$HOME/.local/bin:$PATH"
tripgoctl cluster start
tripgoctl environment start
tripgoctl connect
make migrate
make run
```

`.env` с адресами базы, брокера, Push Service и коллектора создаёт tripgoctl. Make загружает `.env.example`, затем `.env`. Остановка — Ctrl+C; HTTP и gRPC дожидаются запросов, consumer завершает текущее сообщение, воркеры дорабатывают очередь в пределах `SHUTDOWN_TIMEOUT`. `tripgoctl cluster stop` удаляет кластер и данные.

## Настройки

Полный список — [.env.example](.env.example). Адреса компонентов берутся из `.env`, локальные файлы исключены из Git.

| Переменная | Значение / источник |
|---|---|
| HTTP_ADDR / GRPC_ADDR | :8080 / :9091 |
| DATABASE_URL / PUSH_GRPC_ADDR / BROKER_BROKERS | .env от tripgoctl |
| OTEL_EXPORTER_OTLP_ENDPOINT | .env от tripgoctl |
| PUSH_TRANSPORT / PUSH_REQUEST_TIMEOUT | grpc / 1s |
| TRIP_EVENTS_TOPIC | trip.events.v1 |
| TRIP_COMMANDS_TOPIC / TRIP_COMMANDS_DLQ_TOPIC | trip.commands.v1 / trip.commands.v1.dlq |
| CONSUMER_GROUP / CONSUMER_WORKERS | trip-service / 4 |
| BROKER_REQUEST_TIMEOUT | 5s, не меньше 1s |
| CONSUMER_RECONNECT_INTERVAL / CONSUMER_LAG_INTERVAL | 1s / 5s |
| POSITION_CHECK_INTERVAL / POSITION_STALE_AFTER | 30s / 60s |
| POSITION_WORKERS / POSITION_QUEUE_SIZE | 4 / 100 |
| SHUTDOWN_TIMEOUT | 10s |

## API

HTTP-контракт: [OpenAPI](contracts/openapi/trip-service.openapi.yaml). Сохранены создание, получение и завершение поездки, сохранение координат, получение маршрута, `/health` и `/ready`.

gRPC-сервис `tripgo.trip.v1.TripService`: `CreateTrip`, `GetTrip`, `FinishTrip`, `AddPosition`, `ListPositions`. [Proto](contracts/proto/trip/v1/trip_service.proto). Включены health check, reflection, обработка паник, логи, трассировка и метрики.

| Ошибка | gRPC | HTTP |
|---|---|---|
| Валидация | INVALID_ARGUMENT | 400 |
| Поездка не найдена | NOT_FOUND | 404 |
| Поездка завершена | FAILED_PRECONDITION | 409 |
| Водитель занят | ALREADY_EXISTS | 409 |
| Внутренняя ошибка | INTERNAL | 500 |

## События и команды

Форматы JSON: [контракты событий](contracts/events/README.md).

| Топик | Сообщение | Ключ |
|---|---|---|
| trip.events.v1 | TripCompletedEvent | trip_id |
| trip.commands.v1 | CreateTripCommand | driver_id |
| trip.commands.v1.dlq | Исходное необработанное сообщение | исходный ключ |

Событие публикуется после фиксации завершения поездки. Заголовки: `event_type=trip.completed`, `event_id`, `content-type=application/json`. Ошибка публикации даёт Error в логе и увеличивает метрику ошибок, ответ клиенту остаётся успешным. Событие может потеряться при падении между COMMIT и publish или при ошибке брокера: outbox в этой работе нет.

Consumer проверяет JSON и бизнес-правила. Неизвестные поля допускаются. Команды одной партиции обрабатываются последовательно, разные партиции — параллельно с ограничением `CONSUMER_WORKERS`. Автокоммит отключён.

Создание поездки и запись в `processed_commands` выполняются в одной транзакции. Блокировка по command_id защищает от одновременных дублей. Повтор учитывается как duplicate. Ошибка обработки отправляет исходное сообщение в DLQ без повторных попыток; после подтверждения записи коммитится оффсет. Если сама DLQ недоступна, оффсет не коммитится; после переподключения возможна повторная доставка.

DLQ сохраняет исходные заголовки и добавляет `dlq.reason`, `dlq.error`, `dlq.original_topic`, `dlq.original_partition`, `dlq.original_offset`, `dlq.occurred_at`.

## Проверки

```bash
make lint
make test
make test-integration
make generate
```

Интеграционные тесты используют временные схемы PostgreSQL. Проверка Kafka создаёт временные топики и группу, затем удаляет их; `TEST_BROKER_BROKERS` берётся из `BROKER_BROKERS` в Makefile. Бизнес-данные приложения не затрагиваются.

`make generate` требует protoc. Установщик кладёт его в `.tripgo/protoc`, если системного protoc нет. Генерируются HTTP-модели, protobuf и моки.

Метрики: `rpc.server.duration`, `rpc.client.duration`, `messaging.publish.duration`, `tripgo.events.published`, `tripgo.commands.consumed`, `tripgo.consumer.lag`. Ссылки на Grafana, Jaeger и Redpanda Console показывает `tripgoctl connect`.

Проверка на реальном окружении: [результаты](docs/lab04-check.txt), [DLQ](docs/screenshots/lab04-dlq.jpg), [событие](docs/screenshots/lab04-event.jpg).
