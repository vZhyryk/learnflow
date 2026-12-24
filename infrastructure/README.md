# Infrastructure Structure

- `docker/` contains the local development, observability, test and no-docker compose files
- `grafana/provisioning` holds the Grafana data source and dashboard provider, `grafana/dashboards` the versioned dashboard JSON files (workers and queues, resources, API and business); both are mounted into Grafana by `docker/docker-compose.observability.yml`
- Prometheus config and alert rules live in `prometheus/`, the Alertmanager config in `alertmanager/` (see `../docs/observability.md`)
- `postgres/init` is reserved for optional bootstrap SQL scripts
- `redis/` is reserved for local Redis configuration when needed
