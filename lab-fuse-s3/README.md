# FUSE + SQLite, S3 benchmark и Hybrid Storage

В проекте две программы на Go: sqlitefs и s3bench. Их компилирует Docker. На хосте нужны Linux, Docker Compose и доступ к /dev/fuse. В проекте нет C-исходников, CGO отключён. Python внутри контейнера используется только для построения графиков из CSV. Образ benchmark использует linux/amd64, поскольку для Goofys закреплён официальный бинарник этого релиза.

## Быстрый запуск в Codespaces

В терминале перейди в этот каталог. Проверь Docker и FUSE:

```sh
docker version
docker compose version
ls -l /dev/fuse
docker compose build sqlitefs bench
```

Если Docker в Codespace отсутствует, включи [Docker-in-Docker для dev container](https://github.com/devcontainers/features/tree/main/src/docker-in-docker) и перестрой среду. Наличие команды docker ещё не означает, что работает daemon. /dev/fuse должен быть доступен именно на стороне Docker Engine. Если политика Codespaces запрещает передавать устройство или SYS_ADMIN, файловая интеграция запускается на Linux или Docker Desktop с доступом к FUSE. База хранится в Docker volume sqlite-data. MinIO хранит объекты в object-data. Cетевые порты наружу стенд не публикует.

Если в репозитории уже есть devcontainer, добавь `"ghcr.io/devcontainers/features/docker-in-docker:2": {}` в его объект features и выполни **Codespaces: Rebuild Container**. Прочие настройки репозитория можно сохранить.

## 1. FUSE и SQLite

```sh
docker compose up -d sqlitefs
docker compose logs sqlitefs
docker compose exec sqlitefs sh
```

Внутри контейнера:

```sh
mkdir /mnt/sqlite/docs
printf 'hello FUSE\n' >/mnt/sqlite/docs/a.txt
printf 'again\n' >>/mnt/sqlite/docs/a.txt
cat /mnt/sqlite/docs/a.txt
ls -la /mnt/sqlite/docs
stat /mnt/sqlite/docs/a.txt
rmdir /mnt/sqlite/docs          # ожидается Directory not empty
exit
```

```sh
docker compose restart sqlitefs
docker compose exec sqlitefs cat /mnt/sqlite/docs/a.txt
docker compose exec sqlitefs rm /mnt/sqlite/docs/a.txt
docker compose exec sqlitefs rmdir /mnt/sqlite/docs
```

Отдельная автоматическая проверка с временным volume, двумя контейнерами и настоящим размонтированием:

```sh
sh scripts/verify-fuse.sh
```

В сборке выполняются тесты слоя SQLite. Для просмотра их имён можно использовать `docker build --target build --progress plain .` или `go test -v ./internal/store` там, где установлен Go.

### Основные файлы

- [cmd/sqlitefs/main.go](cmd/sqlitefs/main.go) переводит запросы ядра в методы Store и возвращает errno.
- [internal/store/store.go](internal/store/store.go) разрешает путь по parent_id, открывает транзакции и работает с BLOB.
- [internal/store/schema.sql](internal/store/schema.sql) задаёт таблицу, корень и ограничения.
- [internal/store/store_test.go](internal/store/store_test.go) проверяет корректные операции, ошибки и перезапуск.

Файловая система работает в foreground, по одному запросу. У всех записей UID/GID процесса, atime равен mtime, ctime хранит время создания. Поддерживаются базовые права, без chmod/chown и POSIX-семантики доступа к удалённому, но открытому файлу. Точка монтирования должна быть пустой. База, WAL и SHM находятся вне неё.

## 2. Benchmark S3

```sh
docker compose up -d minio
BENCH_PROFILE=smoke docker compose run --rm bench
docker compose run --rm bench
```

Smoke проверяет весь путь с малыми наборами. Full выполняет прогрев и пять измеряемых прогонов B1–B7, с 1 и 4 workers для независимых операций. B6 последователен, поскольку все записи меняют один объект. B7 измеряет один полный листинг, поэтому четыре workers не превращают его в четыре запроса одновременно.

Каждый запуск сохраняет в out собственный каталог с версиями, raw.csv, summary.csv, таблицей совместимости и графиками SVG. Для B1/B2 измеряются 4 КиБ, 1 МиБ и 64 МиБ. B3/B4 используют 100 и 1000 файлов, B5 и B6 - случайные смещения в объекте 64 МиБ. Данные каждого инструмента изолированы отдельным префиксом. Файл out не входит в Git по умолчанию. Для сдачи сохрани нужный каталог результатов отдельно.

В cmd/s3bench/main.go находится матрица нагрузок, управление workers и CSV. В cmd/s3bench/s3.go находятся подписанные запросы PUT, GET, Range и ListObjectsV2. В группах B3/B4 поле cache_state содержит размер набора (100 или 1000), чтобы при сводке не смешивать их задержки.

B2 cold означает перемонтирование клиента, а для s3fs ещё очистку выделенного контейнеру каталога кэша. Warm - повторное чтение. Нативный API помечен first/repeat: серверный кэш MinIO и ОС намеренно не сбрасывается, и повторное чтение всё ещё выполняет GET. Графики из smoke служат проверкой стенда, а не доказательством результатов полной матрицы.

S3-ответы проверяются по статусам и длине. В B6 s3fs вызывает pwrite 100 раз на одном дескрипторе. Длительность каждой попытки в CSV относится к pwrite. Поле batch_seconds включает закрытие файла и завершение записи всей серии. После замера независимый GET сравнивает SHA-256 объекта с ожидаемым. Goofys и прямой PutObject отмечаются как unsupported. Ошибки хранятся в CSV. p50/p95/p99 рассчитаны по успешным операциям, доля успешных опубликована отдельно. Результаты FUSE-клиентов можно сверить с out/…/run.log или выводом Compose. Нативная программа подписывает S3 HTTP-запросы по SigV4.

`docker compose down` останавливает стенд и оставляет данные в именованных томах. Повторные замеры используют новые префиксы, поэтому MinIO накапливает данные между запусками. Для полного удаления лабораторных данных используются тома этого проекта. Результаты в out остаются на диске.

## 3. Hybrid Storage и материалы к защите

- [Исходное задание](docs/assignment.md)
- [Схема компонентов](docs/architecture.svg)
- [Архитектурная записка](docs/architecture.md)
- [Отчёт](docs/report.pdf)
- [Сценарий защиты и ответы](docs/defense.md)
- [Фактические результаты измерений](results/README.md)

Требования: оригинальное задание из приложения. Описание FUSE API и WAL сверено с [Go-FUSE](https://github.com/hanwen/go-fuse), [libfuse](https://libfuse.github.io/doxygen/structfuse__operations.html) и [SQLite WAL](https://www.sqlite.org/wal.html).
