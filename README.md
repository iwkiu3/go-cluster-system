# go-cluster-system

Учебная кластерная система на Go: Controller (СК), Node Agent (СА) и Workload (СПП).

## Архитектура

- **Controller** хранит desired state в памяти, принимает регистрации и heartbeat агентов, выполняет reconciliation и предоставляет REST API.
- **Agent** регистрируется у контроллера, отправляет heartbeat и управляет локальными Docker-контейнерами workload.
- **Workload** — HTTP-сервис с `/health`, `/metrics`, `/work` и `/status`.
- Конфигурации workload предполагается получать контроллером из S3/MinIO и передавать агенту при запуске. Агенту доступ к MinIO не требуется.

## Текущий статус

Начальная структура репозитория. Реализация будет добавляться итерациями: базовые API и модели → агент и workload → Docker lifecycle → scheduler/autoscaling/proxy → тесты и сценарии развёртывания.

## Требования

- Go 1.22+
- Docker Engine на каждой ноде
- Ubuntu 22.04/24.04 для демонстрационного стенда

## Планируемые компоненты

```text
cmd/
  controller/   # СК
  agent/        # СА
  workload/     # СПП
internal/
  api/          # HTTP DTO и маршруты
  controller/   # desired state и reconciliation
  agent/        # регистрация и управление контейнерами
  scheduler/    # размещение реплик
  discovery/    # регистрация нод
  monitoring/   # heartbeat и метрики
  proxy/        # reverse proxy
configs/
deployments/
scripts/
tests/
docs/
```

## Конфигурация

Пример настроек находится в `configs/controller.example.yaml`. Не храните реальные токены и секреты в Git.
