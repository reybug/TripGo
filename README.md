# TripGo — лабораторная работа 2

Сервис создаёт, показывает и завершает поездки. В лабораторной 2 поведение API первой работы сохранено; добавлены архитектурные слои, тесты, линтер, логи, метрики и трейсы. Задание со звёздочкой (мутационное тестирование) не выполнялось.

## Требования и инструменты

Работаем в Ubuntu/WSL 2. Нужны Go 1.27.1 или новее, Git, Make, gcc (пакет build-essential), curl, tar, sha256sum, Docker Desktop с интеграцией Ubuntu и tripgoctl.

```bash
bash scripts/install-tools.sh
export PATH="$HOME/.local/bin:$PATH"
make tools-check
```

Скрипт устанавливает отдельный бинарник **golangci-lint v2.15.0** в `~/.local/bin`, проверяя SHA-256 официального архива. Он не меняет настройки shell. Остальные Go-инструменты уже закреплены в go.mod: `go tool oapi-codegen`, `go tool mockgen`, `go tool goose`. Библиотеки Go скачиваются автоматически при сборке.

## Запуск из чистого клона

```bash
git clone git@github.com:reybug/TripGo.git
cd TripGo
git switch homework/02
bash scripts/install-tools.sh
export PATH="$HOME/.local/bin:$PATH"
tripgoctl cluster start
tripgoctl environment start
tripgoctl connect
make migrate
make run
```

В существующем репозитории повторно делать clone не нужно. Запускайте команды из корня TripGo. `environment.toml` теперь содержит `lab = 2` и компоненты PostgreSQL + observability. Окружения разных лабораторных имеют собственные адреса и базы. Поэтому миграции нужно применить к базе второй работы; таблицы и контракты остаются прежними.

`tripgoctl environment start` создаёт `.env` с адресом PostgreSQL и коллектора. Make читает сначала `.env.example`, затем `.env` и передаёт параметры процессу. Не заменяйте `.env` содержимым примера и не переносите туда адреса первой работы. `tripgoctl connect` показывает актуальные ссылки Jaeger, Grafana и Prometheus.

Сервис занимает терминал. Для запросов откройте второй терминал Ubuntu. Для остановки нажмите Ctrl+C. `tripgoctl cluster stop` удаляет весь кластер с данными, поэтому для обычной остановки сервиса его не используйте.

## Архитектура

```text
HTTP-обработчики -> usecase -> domain/model
                       |
                       v
             интерфейсы потребителя
                       ^
                       |
             repository + transaction

container создаёт реализации и соединяет их.
main читает конфиг, вызывает container.New, запускает и останавливает App.
```

- `internal/domain/trip` хранит данные поездки, ошибки и правила. Метод `Finish` сам проверяет допустимость перехода; `CreateData.Validate` проверяет UUID, цену и координаты. Здесь нет HTTP, PostgreSQL, API-моделей и OpenTelemetry.
- `internal/model` содержит псевдонимы доменных типов для обмена между слоями. Это одно представление поездки, без дублирования полей и потери метода Finish.
- `internal/usecase/trip/create`, `get`, `finish` — по одному пакету на действие. Они знают интерфейсы, модель, доменные правила и переданный logger. Их зависимости объявлены неэкспортируемыми интерфейсами в собственных `contract.go`: потребитель определяет, что ему нужно. Реальный репозиторий и мок подходят под тот же интерфейс без специального объявления в Go.
- `internal/http/trip/create`, `get`, `finish` принимают HTTP, валидируют тело и вызывают usecase. У каждого обработчика свой контракт и сгенерированный мок. Они не импортируют repository или infra.
- `internal/http/domainerror` — единственное место с маппингом доменных ошибок в Problem. `response` сериализует результат и скрывает внутренние подробности ошибки.
- `internal/repository/trip` строит параметризованный SQL через squirrel и выполняет его через pgx. Запросы остались в одном небольшом пакете репозитория. Вне транзакции используется пул, внутри — исполнитель из context.
- `internal/infra/postgres/transaction` управляет транзакциями; вложенный Do переиспользует существующую транзакцию. Ошибка, паника или отмена запроса приводят к откату.
- `internal/infra/postgres` инструментирует пул: otelpgx создаёт спаны, небольшая обёртка добавляет название таблицы и метрику с атрибутами курса. SQL и аргументы запросов в телеметрию не записываются.
- `internal/infra/telemetry` создаёт OTel-провайдеры, JSON-логгер и бизнес-метрики. Провайдеры передаются зависимостями; глобальные tracer/meter/logger не используются.
- `internal/container` — единственное место сборки реального приложения: пул, репозиторий, менеджер транзакций, usecase, обработчики, middleware и сервер.

Зависимости направлены к правилам и интерфейсам, а не к конкретной базе. Для второго транспорта в следующей работе можно будет переиспользовать usecase и добавить новые обработчики. Правила импорта проверяет depguard: сохранён набор курса и дополнительно запрещены generated в domain/usecase, repository/infra в HTTP.

## Поведение и решения из первой работы

Контракт и обе SQL-миграции не менялись. Создание и завершение пишут поездку и историю в одной транзакции с Read Committed. Уникальный частичный индекс защищает водителя от двух активных поездок; завершение использует SELECT FOR UPDATE. Ошибка 23505 конкретного индекса преобразуется в ErrDriverBusy. Время задаёт сервис, в UTC с точностью микросекунд.

`last_position_at` добавляется в базе в лабораторной 3. Пока отсутствующее необязательное поле не включается в ответ. Незаданные nullable-поля опускаются сгенерированной моделью, как допускает контракт.

## Конфигурация

Переменные обязательны для процесса; значения из `.env.example` экспортирует Make. Реальные DATABASE_URL и OTEL_EXPORTER_OTLP_ENDPOINT получает `.env` от tripgoctl. При прямом запуске бинарника или go run переменные нужно экспортировать самостоятельно.

| Переменная | Значение в примере / источник | Назначение |
|---|---|---|
| HTTP_ADDR | :8080 | Адрес HTTP |
| LOG_LEVEL | info | Уровень JSON-логов |
| SHUTDOWN_TIMEOUT | 10s | Общий бюджет остановки |
| HTTP_READ_TIMEOUT | 5s | Чтение запроса |
| HTTP_READ_HEADER_TIMEOUT | 2s | Чтение заголовков |
| HTTP_WRITE_TIMEOUT | 10s | Запись ответа |
| HTTP_IDLE_TIMEOUT | 60s | Ожидание следующего запроса |
| DATABASE_URL | .env от tripgoctl | PostgreSQL |
| DATABASE_MAX_CONNS | 10 | Максимум соединений |
| DATABASE_MIN_CONNS | 2 | Минимум соединений |
| DATABASE_MAX_CONN_LIFETIME | 30m | Срок жизни соединения |
| DATABASE_CONNECT_TIMEOUT | 5s | Подключение и стартовый Ping |
| DATABASE_QUERY_TIMEOUT | 3s | Бюджет запроса и транзакции |
| OTEL_SERVICE_NAME | trip-service | Имя сервиса |
| SERVICE_VERSION | lab02 | Версия в атрибутах ресурса |
| OTEL_EXPORTER_OTLP_ENDPOINT | .env от tripgoctl | Коллектор |
| OTEL_EXPORTER_OTLP_PROTOCOL | http/protobuf | Также поддерживается grpc |
| OTEL_RESOURCE_ATTRIBUTES | service.namespace=tripgo,deployment.environment=local | Атрибуты ресурса |
| OTEL_TRACES_SAMPLER | parentbased_always_on | Правило выборки трейсов |
| OTEL_TRACES_SAMPLER_ARG | 1 | Доля для traceidratio и parentbased_traceidratio |
| OTEL_METRIC_EXPORT_INTERVAL | 5000 | Интервал экспорта в миллисекундах |
| OTEL_EXPORTER_OTLP_TIMEOUT | 1000 | Таймаут отправки в миллисекундах |
| TEST_DATABASE_URL | по умолчанию DATABASE_URL в Make | База интеграционных тестов |

Поддерживаемые sampler: always_on/off, parentbased_always_on/off, traceidratio и parentbased_traceidratio. Неверные обязательные параметры останавливают старт с ошибкой. При недоступном коллекторе HTTP продолжает работать: экспорт асинхронный, окончательно неотправленная пачка отмечается JSON-предупреждением и теряется, а не блокирует запрос. Временные отказы отрабатывает OTLP-экспортёр в пределах своего таймаута. Конфигурацию подключения к БД и значения пула проверяем при старте, включая Ping.

## Тесты и линтер

```bash
make lint
make test
make test-integration
```

`make lint` запускает golangci-lint с `.golangci.yml` курса и проверку форматирования gofumpt/gci. Обязательные линтеры не отключены, nolint не используется.

`make test` запускает все unit-тесты с `-race -count=2`. Покрытие считается по пакетам `domain/...` и `usecase/...` и печатается через `go tool cover`. Моки генерируются в `mocks_test.go` рядом с потребителем; используются gomock-контроллеры и проверки результатов, а не реальные внешние сервисы.

Интеграционные тесты отделены `//go:build integration`. Они работают с настоящим PostgreSQL из окружения, создают отдельную схему на каждый тест, применяют две существующие миграции и удаляют схему после теста. Нужны права CREATE SCHEMA. Обычные поездки не читаются и не удаляются. Можно указать отдельную тестовую базу:

```bash
make test-integration TEST_DATABASE_URL='строка_подключения_к_тестовой_базе'
```

Проверяются: сохранение и чтение, история, занятый водитель, завершение, откат второй вставки, вложенная транзакция, откат после паники и отмены контекста. Два теста с 20 параллельными запросами проверяют единственное успешное создание и завершение. Ещё один интеграционный тест запускает приложение с локальным приёмником OTLP: проверяет экспорт HTTP/DB-спанов и всех метрик, затем отключает приёмник и проверяет создание поездки.

## Генерация и сборка

```bash
make generate
make build
```

`make generate` воспроизводит API первой лабы и все моки. Результаты генерации коммитятся и вручную не редактируются. Комментарии `go:generate`, `go:build` и комментарии генератора служат инструментам. Новых ручек и миграций во второй работе нет.

## Проверка HTTP

Во втором терминале задайте BASE_URL, соответствующий HTTP_ADDR. Для значения :8080 из примера:

```bash
export BASE_URL=http://localhost:8080
curl -i "$BASE_URL/health"
curl -i "$BASE_URL/ready"
curl -i -X POST "$BASE_URL/api/v1/trips" \
  -H 'Content-Type: application/json' \
  -d '{"user_id":"5cb72c04-7650-45c9-a79b-bcdba0631e0c","driver_id":"8860b315-ec86-42eb-a17c-7c163d721ff5","start_point":{"latitude":59.9398,"longitude":30.3146},"end_point":{"latitude":59.9290,"longitude":30.3626},"price":1450}'
```

Ожидается 201 и Location. Скопируйте id в переменную TRIP_ID:

```bash
export TRIP_ID=сюда_UUID_созданной_поездки
curl -i "$BASE_URL/api/v1/trips/$TRIP_ID"
curl -i -X POST "$BASE_URL/api/v1/trips/$TRIP_ID/finish"
curl -i -X POST "$BASE_URL/api/v1/trips/$TRIP_ID/finish"
```

Ожидается 200, 200, 409 trip_completed. Некорректный UUID — 400 invalid_request; отсутствующая поездка — 404 trip_not_found. В JSON запрещены лишние поля, в том числе внутри координат. Ошибка базы даёт 500 internal_error без SQL и прочих подробностей в теле.

## Логи, метрики и трейсы

Порядок middleware: Recover -> Tracing -> Logging -> Metrics -> router. Перед обработкой определяется шаблон маршрута через chi, поэтому HTTP-метрики и имя спана не содержат конкретных tripId. Ответ небольшого JSON API буферизуется до выхода из цепочки: при панике можно отбросить частичный ответ и вернуть полноценный Problem 500. Стриминг этим API не предусмотрен.

Одна запись `request handled` создаётся после обработки запроса. Поля: service, method, route, status, duration_ms, trace_id и span_id. Для 2xx/4xx используется Info, для 5xx — Error. Тела запросов и ответов не логируются. Создание и завершение поездки пишутся отдельно в usecase только после успешного COMMIT. Логгер получает trace_id/span_id из контекста, а вне спана пишет пустые значения.

По W3C TraceContext сохраняется связь с входящим traceparent. Имя HTTP-спана: метод и шаблон маршрута. Каждый запрос PostgreSQL получает вложенный спан и атрибуты db.operation.name и db.collection.name. Ошибки отмечены codes.Error и error.type.

Метрики:

- http.server.request.duration — histogram, секунды; method, route, status_code.
- http.server.active_requests — up-down counter; method, route.
- db.client.operation.duration — histogram, секунды; operation, collection, error.type.
- tripgo.trips.created и tripgo.trips.completed — counters без лейблов.
- tripgo.trips.active — gauge без лейблов, число активных поездок в момент сбора.

Полные ключи HTTP-лейблов: http.request.method, http.route, http.response.status_code. Данные уходят только по OTLP в коллектор. Названия Jaeger/Grafana/Prometheus не используются в коде сервиса.

## Что показать и приложить к PR

1. Откройте ссылки из `tripgoctl connect`.
2. Создайте поездку и найдите в консоли JSON-запись `request handled` со статусом 201. Скопируйте trace_id.
3. В Jaeger найдите этот trace_id: должны быть HTTP-спан POST /api/v1/trips и вложенные операции PostgreSQL. Сохраните скриншот.
4. Через несколько секунд после запросов откройте Grafana Explore с источником Prometheus. Найдите `http_server_request_duration_seconds_count` и `tripgo_trips_created_total` (точные имена видны в автодополнении после преобразования OTLP в Prometheus). Сохраните скриншот метрик или соответствующего дашборда. Для наглядного графика сделайте несколько поездок с разными driver_id и выберите подходящий диапазон времени.
5. Проверьте, что trace_id из лога действительно совпадает с Jaeger. Скриншот одной только пустой страницы не подтверждает экспорт.

Если метрики пока пусты, проверьте OTLP endpoint/protocol из `.env`, подождите интервал экспорта и сделайте новые запросы. При отказе коллектора процесс остаётся жив; автотест проверяет это отключением локального OTLP-приёмника. Проверку именно в окружении курса и скриншоты нужно выполнить после запуска у себя.

PR: `homework/02` -> `main` своего форка. В описании нужны схема слоёв, решения и настоящие скриншоты Jaeger/Grafana. До проверки не мержить. Описание первой работы сохранено в `docs/lab01.md` для истории; актуальные команды и структура приведены здесь.
