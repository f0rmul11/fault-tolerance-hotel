# hotelctl

Go CLI для управления стендом. Конфигурация: `../hotel.yaml`.
Для сборки нужны Go 1.26.1+. Команды стенда требуют запущенный Docker с Linux-контейнерами; `config get/set` подключаются напрямую к etcd и работают без Docker.

Из корня проекта:

```bash
go run ./hotelctl/cmd/hotelctl up  # запуск без отдельной сборки CLI
make build                       # собрать ./bin/hotelctl
```

Ниже `hotelctl` означает `./bin/hotelctl`.

| Команда | Назначение |
|---|---|
| `up [SERVICE...]` | Запустить k3s, собрать и развернуть сервисы, дождаться готовности |
| `build [SERVICE...]` | Собрать образы; без имён — все сервисы |
| `deploy [SERVICE...]` | Развернуть ранее собранные образы |
| `config get SERVICE VARIABLE` | Прочитать override из etcd и его revision |
| `config set SERVICE VARIABLE VALUE` | Изменить runtime-переменную сервиса в etcd |
| `status [-o json]` | Состояние приложений и инфраструктуры |
| `components` | Имена всех компонентов для управления |
| `access` | Локальные адреса API, Kafka UI, etcd и PostgreSQL |
| `hosts [--install / --remove]` | Показать/установить/удалить блок имён БД в hosts; запись требует sudo |
| `start COMPONENT...` | Запустить компоненты без сборки и миграций |
| `restart COMPONENT...` | Остановить и запустить компоненты с исходным числом реплик |
| `logs COMPONENT [-f] [--tail 100]` | Логи новейшего Pod приложения или зависимости |
| `doctor` | Проверить конфигурацию, Docker, порты и k3s |
| `smoke` | Проверить gRPC Echo всех сервисов, admin и HTTP gateway |
| `smoke --business` | Дополнительно создать, активировать и отменить тестовую бронь; проверить Kafka-обмен и stdout Notification |
| `reset --yes` | Согласованно очистить учебные БД/Kafka и восстановить seed |
| `stop [COMPONENT...]` | С именами — остановить выбранные компоненты; без имён — весь k3s. Данные сохраняются |
| `destroy` | Удалить стенд **вместе с данными** |
| `kubectl ARGS...` | Выполнить kubectl внутри k3s |
| `completion SHELL` | Автодополнение: bash, zsh, fish, powershell |
| `COMMAND --help` | Справка по команде |

Общие флаги: `--project DIR`, `--config FILE`; версия — `--version`.
Таймаут: `up --timeout 15m`, `config get/set --timeout 5s`, остальные команды — `--timeout 5m` (кроме `kubectl`).
Перед `kubectl` указываются `--project` и `--config`; `exec -t` не поддерживается.
`logs -f` работает до Ctrl+C независимо от `--timeout`.

```bash
./bin/hotelctl build api-gateway
./bin/hotelctl deploy api-gateway
./bin/hotelctl logs api-gateway -f
./bin/hotelctl kubectl -n hotelflow get pods
```

`hotel.yaml` содержит версию k3s и список сервисов; стандартные пути CLI определяет сам.
Порты назначаются по порядку списка; фактические адреса показывает `status`.

## Проверка бизнес-сценария

```bash
./bin/hotelctl smoke --business --timeout 3m
# Или без сборки CLI:
make smoke-business
```

Команда проверяет справочник Hotels/Review и выбирает свободный номер на текущий период
с учётом минимальной длительности. Через публичный HTTP API она создаёт CONFIRMED,
повторяет запрос с тем же ключом и проверяет отказ при пересечении. Затем ждёт EXPECTED
в Check-in, активирует бронь до ACTIVE/CHECKED_IN и отменяет до CANCELED в обоих сервисах.
В конце проверяет доступность номера и три push-лога Notification с UUID correlation_id.
Так проверяются доставка через outbox/inbox и оба направления request/reply.

Каждый запуск использует новые actor_id и ключи идемпотентности. При успехе номер освобождён,
но отменённая тестовая бронь, события и уведомления остаются для просмотра в AKHQ.
Команда не меняет каталог и не очищает чужие данные. Если свободных номеров нет, она завершится
с понятной ошибкой. Запускайте её последовательно на учебном стенде без параллельного изменения
выбранного номера.

В случае ошибки после создания выполняется попытка отмены с отдельным лимитом 30 секунд.
Если сервисы недоступны или операция ещё выполняется, отмена может не пройти: команда сообщает
booking_id и ошибку. actor_id и ключ создания выводятся до запроса, чтобы повторить его при
потере ответа. Ненулевой код завершения означает неуспешную проверку.

`up` только запускает стенд и ждёт готовности Kubernetes: не вызывает Echo, HTTP API или smoke.
Миграции и статические справочники применяются при запуске.
`smoke` запускается отдельно; без флага `--business` проверяет доступность и не создаёт броней.
`--timeout` ограничивает проверки, но аварийная попытка отмены может добавить до 30 секунд.
Проверка не отключает Kafka и не является нагрузочным тестом.

## Сброс учебных данных

```bash
./bin/hotelctl reset --yes --timeout 5m
# Или из корня без сборки CLI:
make reset
```

Команда предназначена для работающего локального стенда с текущей схемой и конфигурацией.
Она очищает четыре БД, включая HTTP-ключи и записи inbox/outbox, и восстанавливает
3 отеля, 11 номеров и 2 рейтинга. В Kafka reset пересоздаёт шесть топиков:
`booking.events.v1`, `checkin.events.v1`, `review.rating.events.v1`, `notification.booking.retry.1.v1`,
`notification.booking.retry.2.v1` и `notification.booking.dlq.v1`. У каждого три
партиции, replication factor 3 и min ISR 2. Команда удаляет offsets групп Booking,
Check-in и Notification, включая обе retry-группы.
История Goose, схемы таблиц, PostgreSQL, Kafka, образы и том k3s сохраняются.
Автоматической резервной копии каждого reset нет; `--yes` явно подтверждает удаление учебных данных.

Перед очисткой останавливаются все шесть приложений с ожиданием удаления Pod.
Reset Job выполняет очистку и seed каждой БД в одной локальной транзакции, затем Kafka.
После успеха возвращается исходное число реплик; Gateway запускается последним.
Исходно выключенный сервис остаётся выключенным. Запускается обычный smoke для включённых сервисов,
а не business smoke: в чистом стенде не должны появляться новые тестовые брони.

Во время reset не отправляйте внешние сообщения, не меняйте конфигурацию, реплики и данные вручную.
Состояние операции сохраняется в `.local/hotelctl/state.json`. При ошибке или Ctrl+C
повторите `reset --yes`: активный Job дождётся завершения, неуспешный — пересоздан.
Приложения остаются остановленными, пока очистка не закончилась. `up` и `deploy` в этот момент
возвращают указание завершить reset. Если очистка уже прошла, повтор продолжит запуск приложений
без повторной очистки. Job имеет лимит 5 минут; диагностировать его можно через `hotelctl kubectl`.

Reset не применяет изменённые inplace-миграции к уже существующей старой схеме.
Для полного пересоздания такого учебного стенда используются отдельные `destroy` и `up`.
После reset можно запустить `make smoke-business`; эта проверка снова оставит отменённую бронь и события.

## Runtime-конфигурация в etcd

```bash
./bin/hotelctl config get hotels rooms_list_enabled
./bin/hotelctl config set hotels rooms_list_enabled true
./bin/hotelctl config set hotels rooms_list_enabled false
```

CLI выбирает сервис из `hotel.yaml`, читает `<service.context>/config/rtconfig.yaml`
и проверяет имя, тип, `writable` и string enum выбранной переменной до подключения к etcd.
Сейчас сервисный каталог есть у Hotels; для другого сервиса нужно сначала добавить его каталог.
Ключи из Go registry `rtconfig/system` этой командой не редактируются.
CLI не импортирует внутренние пакеты сервисов: границей служат YAML-каталог и JSON-скаляры в etcd.
При чтении сервис независимо проверяет весь snapshot, поэтому CLI не заменяет reader validation.

Адрес по умолчанию — `http://127.0.0.1:2379`, окружение — `dev`.
Ключ строится как `/<stand.name>/<env>/services/<service>/rtconfig/v1/values/<variable>`;
стандартное имя стенда — `hotelflow`. `--prefix` явно заменяет весь префикс выбранного сервиса.

```bash
./bin/hotelctl config set hotels rooms_list_enabled true \
  --endpoints=http://127.0.0.1:12379 --env=dev --timeout=5s
```

Отдельный `config-etcd` с постоянным PVC разворачивается через `hotelctl up/deploy`.
Порт `127.0.0.1:2379` постоянно публикуется при `up`; туннель и отдельный терминал не нужны.
Внутри кластера адрес — `http://config-etcd.hotelflow.svc.cluster.local:2379`.
Reader в Hotels запускается автоматически. Успешный `set` подтверждает запись в хранилище;
обновление reader асинхронное. Readiness Hotels (`runtime_config=success`) требует первого
валидного snapshot из etcd, но не подтверждает применение конкретной revision. После загрузки
потеря etcd не отменяет готовность последнего валидного состояния. `rooms_list_enabled=false`
запрещает ListRooms с gRPC FailedPrecondition / HTTP 409; true разрешает чтение номеров из БД
Hotels без Review. Значение флага не влияет на readiness. Defaults остаётся false.
`get` показывает значение из etcd; если ключ отсутствует — YAML default с `source=default revision=0`.
Он не опрашивает локальный snapshot сервиса и не показывает его last-known-good состояние.

Значение передаётся обычным CLI-аргументом; JSON-кодирование выполняется автоматически:

| Тип | Пример аргумента | Значение в etcd |
|---|---|---|
| `bool` | `false` | `false` |
| `string` | `'maintenance mode'` | `"maintenance mode"` |
| `duration` | `250ms` | `"250ms"` |
| `int` / `int64` | `42` | `42` |
| `uint` / `uint64` | `18446744073709551615` для uint64 | точное JSON-число |
| `float64` | `1.5` | `1.5` |

Для отрицательного числа используйте завершитель флагов: `config set SERVICE VARIABLE -- -1`.
Переполнение, NaN/Inf, неверный bool, enum, readonly и JSON value больше 1 KiB отвергаются.
Для string не нужно вручную добавлять JSON-кавычки: они стали бы частью самой строки.
Изменение значения не переписывает YAML и не требует генерации кода.

Каждый `set` читает текущий ModRevision и выполняет compare-and-swap.
При конкурентном изменении команда завершается конфликтом и не повторяет запись автоматически.
Для защиты ранее прочитанного значения передайте revision из `get` явно:

```bash
./bin/hotelctl config set hotels rooms_list_enabled false --expect-revision=42
# Создать override только если ключ ещё отсутствует:
./bin/hotelctl config set hotels rooms_list_enabled true --expect-revision=0
```

При потере ответа команда возвращает ошибку без сообщения об успехе. Сначала выполните `get`
и проверьте хранилище перед повтором. Повторный `get` показывает текущее состояние, но не доказывает,
какой именно writer его установил. Вызов `hotelctl reset` runtime overrides не очищает.

Для защищённого etcd используются отдельные operator credentials с read/write на service prefix:

```bash
# HOTELCTL_ETCD_PASSWORD задаётся в окружении вне аргументов команды.
./bin/hotelctl config set hotels rooms_list_enabled false \
  --endpoints=https://config-etcd.example:2379 \
  --user=config-writer --cacert=/path/to/ca.pem
```

`--password-env NAME` выбирает другую переменную окружения. Для mTLS добавьте
`--cert=/path/to/client.pem --key=/path/to/client-key.pem`. TLS-проверка сертификата остаётся включённой.
Пароль не принимается внутри URL endpoint или отдельным значением аргумента.

Unit-проверки входят в `go test -race ./...`. Отдельный suite запускает свой временный etcd
на случайных loopback ports и проверяет команды, JSON, CAS, изоляцию сервисов/окружений,
offline timeout и authentication/RBAC:

```bash
cd hotelctl
ETCD_BIN=/absolute/path/to/etcd go test -race -tags=integration ./pkg/cmd/config -count=1
```

## Остановка отдельных компонентов

`hotelctl stop kafka booking-postgres` задаёт Deployment replicas=0 и ждёт удаления Pod.
Он не удаляет PVC, БД или Kafka topics. `start` возвращает сохранённое количество реплик,
по умолчанию 1, и ждёт готовности. Повторный stop не затирает сохранённое число нулём.
`restart` делает stop/start, поэтому создаёт реальный перерыв; для уже остановленного компонента
нужно использовать start. Сборки, миграций и сброса данных эти команды не выполняют.
При ошибке или Ctrl+C восстановление выполняется через start; число реплик сохраняется до изменений.
Несколько имён проверяются до первого изменения; сетевой сбой может оставить частичный результат,
который виден через status. Команды блокируются при незавершённом reset.

Компоненты: шесть приложений из hotel.yaml, четыре `*-postgres`, `kafka`, `kafka-2`, `kafka-3`, `kafka-proxy`, `akhq`, `config-etcd`.
Имена `kafka`, `kafka-2`, `kafka-3` соответствуют Deployment `booking-kafka`, `booking-kafka-2`, `booking-kafka-3`. Кластерные системные Pod сюда не входят.
`logs` также принимает имена зависимостей. Список доступен без Docker: `hotelctl components`.

`stop` без аргументов останавливает весь контейнер k3s, как и раньше; возобновление — `up`.
`up/deploy` снова применяют манифесты и могут вернуть остановленные компоненты: в ходе
эксперимента используйте именно stop/start, а не deploy.

## Наблюдаемость

`observability.enabled: true` в `hotel.yaml` включает Collector, Jaeger memory, Loki, Grafana, Prometheus, Kafka Exporter и kube-state-metrics. Один `deploy/observability/collector.yaml` содержит pipelines для трейсов, логов и метрик.
`up/deploy` применяют единый набор манифестов `deploy/observability`. Команды `components/status/start/stop/restart/logs` поддерживают `otel-collector`, `jaeger`, `loki`, `grafana`, `prometheus` и `kafka-exporter`.
`access` показывает постоянные адреса Jaeger `http://localhost:16686` и Grafana `http://localhost:3000`. Пароль Grafana создается один раз в Secret `hotelflow/grafana-admin`.
Оба UI-порта публикуются на loopback. При первом изменении портов runtime пересоздает k3s-контейнер с прежним томом;
host/NodePort конфликты проверяются до остановки работающего кластера. `destroy/reset` для этого не нужны.
Jaeger не сохраняет историю после остановки/рестарта. Loki/Grafana используют PVC; Prometheus также использует PVC; метрики registry поступают через OTLP без scrape.
Подробнее: [трейсы, логи и метрики](../deploy/observability/README.md).

## Rolling restart и состояние Pod

```bash
./bin/hotelctl rollout restart hotels
./bin/hotelctl status hotels
./bin/hotelctl status hotels --watch
```

`rollout restart` запускает замену Pod по текущей стратегии Deployment. Образ и количество
реплик сохраняются. Команда возвращается после запуска обновления; прогресс виден в `status`.
Приостановленный или остановленный Deployment команда не изменяет.

`status SERVICE` показывает Pod, ревизию, статус, Ready, проверку `runtime_config` и число
перезапусков. `--watch` обновляет таблицу до Ctrl+C. `--output json` выводит JSON;
в watch-режиме — отдельный массив на каждое обновление. Без SERVICE сохраняется общий статус стенда.

## gRPC-нагрузка через Framer

```bash
./bin/hotelctl load \
  --addr 127.0.0.1:9090 \
  --method api_gateway.hotels.v1.HotelsService/ListRooms \
  --data '{"hotel_id":"cdd4685e-c610-4e7e-95ee-c51fb6807400"}' \
  --rps 50 --duration 2m
```

Замените `hotel_id` на существующий ID вашего стенда. Метод и тело произвольные:
утилита повторяет заданный unary gRPC-запрос с постоянным общим RPS.

| Параметр | Назначение |
| --- | --- |
| `--addr` | gRPC endpoint `host:port` |
| `--method` | Полное имя `package.Service/Method` |
| `--data` / `--data-file` | JSON-тело или путь к файлу; по умолчанию `{}` |
| `--rps`, `--duration` | Частота запросов и длительность подачи нагрузки |
| `--clients` | Количество соединений, по умолчанию 1; RPS общий |
| `-H 'key:value'` | Metadata; параметр можно повторять |
| `--proto`, `--import-path` | Proto-файлы и каталоги импорта, если reflection недоступна |
| `--report-dir` | Каталог запусков вместо `.local/hotelctl/load` |

При первом запуске закреплённая версия Framer собирается автоматически: нужны Git, Go
и доступ к GitHub/Go modules. Далее используется локальная копия.
В терминале отображаются отправка, успешные ответы и ошибки; в конце — коды результатов.
Подробный отчёт каждого запуска сохраняется в `phout.tsv`.

Поддерживается plaintext gRPC без TLS и streaming. Timeout запроса в Framer — 11 секунд;
после окончания подачи нагрузки утилита дожидается ответов. Ctrl+C останавливает нагрузку,
при этом отчёт может быть неполным. Framer не восстанавливает потерянные соединения автоматически:
для тестирования релизов backend используйте стабильную входную точку Gateway.


## Pushback для retry-демо

```bash
./bin/hotelctl fault api-gateway booking --unavailable --pushback-ms 1500 --duration 1m
./bin/hotelctl fault api-gateway booking --unavailable --pushback-ms=-1 --duration 1m
./bin/hotelctl fault api-gateway booking --clear
```

Запускайте по одной команде; дождитесь `ACTIVE` и отправьте запрос из UI или через `load --data-file`.
`--pushback-ms` дополняет `--unavailable`: запрос отклоняется до обработки сервисом,
клиент получает gRPC `Unavailable` и trailer `grpc-retry-pushback-ms`. Неотрицательное
значение задаёт паузу в миллисекундах (0 — без паузы), -1 запрещает retry. Без флага
pushback отсутствует. Допустимый диапазон: -1…2147483647; сочетание с задержкой ответа
или `--clear` отклоняется. Правило действует на выбранной связи, reflection исключена.

Таймер, Ctrl+C и `--clear` снимают и отказ, и pushback. После SIGKILL нужен `--clear`.
Клиентский backoff и бюджет настраиваются YAML библиотеки в Gateway. Для нагрузки
достаточно `--data-file`: Framer повторяет одно тело, не генерирует новые брони и ключи.

После обновления исходников пересоберите CLI (`make build`) и примените инфраструктурный
шаблон через `./bin/hotelctl deploy api-gateway` на запущенном стенде. Старую инфраструктуру
команда с pushback распознаёт и возвращает инструкцию обновления, не включая неполный сбой.


`deploy` ждёт готовности новой ревизии и исчезновения завершающихся Pod выбранного Deployment. Это позволяет начинать следующий нагрузочный прогон после возврата команды, не смешивая старую и новую конфигурации.

## Выборочные сбои для урока 4

```bash
./bin/hotelctl fault api-gateway booking --slowdown 800ms --percent 3 --duration 4m
./bin/hotelctl fault hotels review --slowdown 8s --direction handler --duration 3m
./bin/hotelctl fault hotels review --unavailable --duration 4m
```

Запускать по одной команде, дождаться `ACTIVE`, затем подавать запросы из второго терминала.
`--percent` задаёт вероятность сбоя каждой физической попытки: целое 0–100, default 100.
Применяется к request/response delay и Unavailable; 0 отключает инъекцию. Hedging-дубль
выбирается независимо от primary. Это задержка на связи, не замедление выбранного pod.
Ctrl+C и истечение duration снимают правило. С `--clear` процент не передаётся.

Для нескольких групп задержек на связи api-gateway → booking:

```bash
./bin/hotelctl fault api-gateway booking \
  --delay-profile '8:150ms,2:800ms' --duration 5m --timeout 6m
```

8% физических попыток получают +150ms, ещё 2% — +800ms, остальные 90% идут без
добавленной задержки. Группы взаимоисключающие; для hedge выполняется новый выбор.
Формат — `процент:задержка`, сумма процентов не больше 100. Режим работает только
с `--direction request` и не совмещается с `--percent`, `--slowdown`, `--unavailable`
или `--pushback-ms`. Ctrl+C, истечение времени и `--clear` снимают профиль.
Перед первым использованием обновите CLI и Envoy: `make build`, затем
`./bin/hotelctl deploy api-gateway`.

Для сравнения настроек hedging под этим профилем можно включить `warmup: true`
в конфиге handler: дубли начнут запускаться после заполнения `window_size` измерений.
При окне 1000 и 30 RPS прогрев занимает около 34 секунд; нагрузку запускайте уже
при активном сбое. По умолчанию warmup выключен; у handler задаётся явно.

Envoy балансирует RPC к Booking по адресам headless Service `booking-headless`; для опыта
поднять три Booking pod. Поля access log `traceparent`, `injected_delay_ms` и `upstream_host` позволяют
сопоставить попытки одной трассы, инъекцию и фактического адресата. Обычный round-robin не гарантирует другой pod для каждого дубля.

Hedging включается в Gateway YAML только для ListBookings, CB — в Hotels YAML для GetHotelRatings,
fallback — через runtime-флаг `hotelctl config set hotels review_fallback_enabled true` (default false). Конструкторы исходных пакетов сохранены:
`hedge.NewHedger(cfg).UnaryClientInterceptor()` и `circuit.NewCircuitBreaker(cfg).UnaryClientInterceptor()`.
Они создаются при инициализации соединений. После YAML-изменения выполнить build/deploy;
активный fault перед этим остановить. Исходная конфигурация оставляет защиты выключенными.

`--direction handler` доступен для `hotels review`: Envoy передаёт параметр задержки,
а Review ждёт внутри server span GetHotelRatings до таймера или отмены контекста.
В Jaeger видны `demo.handler_delay_ms`, `demo.delay.started` и `demo.delay.canceled`.
Перед первым запуском: `hotelctl build review` и `hotelctl deploy review` (обновляет и Envoy).
Ctrl+C/окончание duration снимают правило для новых запросов; `--clear` очищает все режимы связи.

Для CB-демо используйте `hotelctl fault hotels review --unavailable --direction handler --duration 4m`.
Отказ возвращает сам Review: его server span и метрики учитывают входящий запрос, поэтому
снижение Review RPS показывает эффект CB. Это детерминированная имитация отказа, не тест перегрузки.
Обычный `--unavailable` остаётся отказом Envoy до downstream; handler-режим не поддерживает pushback.
Перед первым запуском обновите CLI (`make build`), `hotelctl build hotels review` и
`hotelctl deploy hotels review`. Fallback читается из локального snapshot rtconfig на каждый
вызов, изменения etcd применяются через watch без redeploy. При потере etcd сохраняется
последний валидный snapshot; до первого sync Hotels не готов. Ошибка чтения флага даёт false.


## Потеря ответа Kafka для урока 7

```bash
./bin/hotelctl fault-kafka --duration 200ms --timeout 2m
./bin/hotelctl fault-kafka --clear
```

Команда затрагивает только Booking producer. Предварительно создать бронь при одной
реплике Booking и дождаться её появления в Check-in. После `ACTIVE` отменить эту же бронь:
ключ выбирает уже прогретую партицию. Не отправлять другие события параллельно.

Toxiproxy удерживает downstream-ответы. hotelctl читает конец партиций напрямую,
ждёт новую запись в booking.events.v1, затем закрывает TCP и через 200ms восстанавливает
все три proxy. Диапазон `--duration`: 1ms–1s; это длительность разрыва после append,
а `--timeout` ограничивает весь опыт. Само приложение запросов не повторяет: наблюдаем
retry внутри Sarama. Без идемпотентности в Kafka появляется дубль; с ней повтор этой
отправки не добавляет запись. Новый вызов приложения и новый producer — другая гарантия.

При завершении, ошибке или Ctrl+C инъекция снимается. После SIGKILL или аварии компьютера
выполнить `--clear`; если восстановление не удалось, команда возвращает ошибку.
Прямой consumer listener, AKHQ и репликация не проходят через proxy.
Полный [сценарий producer](../demo/module-7/lesson-07-producer-demo-cheatsheet.md).

### Valkey

`hotelctl up` применяет `deploy/booking-dependencies/valkey.yaml` и инициализирует
кластер в init-контейнере `valkey-cluster` общего migration Job, вместе с подготовкой
БД и топиков. Три шарда имеют по одной реплике; перед запуском приложений ожидается
готовность всех шести Pod. Подробности: [Valkey](../deploy/booking-dependencies/valkey.md).
