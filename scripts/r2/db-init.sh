#!/usr/bin/env bash
set +x
set -euo pipefail
umask 077

root=$(cd "$(dirname "$0")/../.." && pwd -P)
deployment="$root/deploy/r2"
go_bin=${GO:-go}

fail() {
    printf 'R2 資料庫停止：%s\n' "$*" >&2
    exit 1
}

mode=${1:-init}
selection=${2:-all}
[[ $# -le 2 ]] || fail '用法 db-init.sh [init|snapshot] [all|airedale|collie|webhook-receiver]'
case "$mode" in
    init|snapshot) ;;
    *) fail "未知模式 $mode" ;;
esac
case "$selection" in
    all) services=(airedale collie webhook-receiver) ;;
    airedale|collie|webhook-receiver) services=("$selection") ;;
    *) fail "未知服務 $selection" ;;
esac

[[ -f "$root/services/dbcheck/go.mod" && -d "$root/services/dbcheck/cmd/dbcheck" ]] ||
    fail '共用 dbcheck 尚未整合'
command -v "$go_bin" >/dev/null || fail '找不到 Go'
command -v openssl >/dev/null || fail '找不到 openssl'

for service in "${services[@]}"; do
    db_dir="$root/services/$service/db"
    migration="$db_dir/migrations/V1__init.sql"
    [[ -s "$migration" && ! -L "$migration" ]] || fail "$service 缺少 V1"
    sql_files=$(find "$db_dir/migrations" -iname '*.sql' -print)
    [[ "$sql_files" == "$migration" ]] || fail "$service 必須只有 V1__init.sql"
    if [[ "$mode" == init ]]; then
        [[ -s "$db_dir/manifest.json" ]] || fail "$service 缺少 manifest.json"
    else
        manifest="$db_dir/manifest.json"
        [[ ! -L "$manifest" && ( ! -e "$manifest" || -f "$manifest" ) ]] ||
            fail "$service manifest 路徑不符"
    fi
done

# dbcheck connects through a loopback port on the Docker host.
if [[ -n ${DOCKER_CONTEXT:-} || -z ${DOCKER_HOST:-} ]]; then
    docker_context=$(docker context show)
    docker_host=$(docker context inspect "$docker_context" --format '{{.Endpoints.docker.Host}}')
else
    docker_host=$DOCKER_HOST
fi
case "$docker_host" in
    unix:///*|npipe://*) ;;
    *) fail '需要本機 Docker daemon' ;;
esac

selector=${R2_PROJECT:-dev}
if [[ "$mode" == snapshot ]]; then
    selector="manifest-$(openssl rand -hex 8)"
fi
[[ "$selector" =~ ^[a-z0-9][a-z0-9-]*$ ]] || fail 'R2_PROJECT 僅接受小寫英數及連字號'

private_dir() {
    [[ ! -L "$1" ]] || fail "拒絕符號連結 $1"
    mkdir -p "$1"
}

private_dir "$root/.feedback-desk"
private_dir "$root/.feedback-desk/r2"
state_root="$root/.feedback-desk/r2/$selector"
if [[ "$mode" == snapshot ]]; then
    mkdir "$state_root" || fail '無法建立全新 manifest 專案'
else
    private_dir "$state_root"
fi

compose() {
    COMPOSE_REMOVE_ORPHANS=false COMPOSE_IGNORE_ORPHANS=true \
        docker compose --project-name "$R2_COMPOSE_PROJECT" --project-directory "$deployment" \
        --env-file /dev/null -f "$deployment/compose.yaml" "$@"
}

init_database() (
    service=$1
    db=$service
    if [[ "$service" == webhook-receiver ]]; then
        db=receiver
    fi
    state="$state_root/$db"
    lock="$state_root/$db.lock"
    credentials="$state/credentials"
    fresh=0
    R2_COMPOSE_PROJECT=''
    R2_VAULT_PASSWORD=''
    project_pattern="^airedale-r2-$selector-$db-[0-9a-f]{16}$"

    mkdir "$lock" || fail "$selector/$db 已鎖定"
    trap '
        status=$?
        rmdir "$lock" || :
        if (( status != 0 )); then
            preserved_project=$db
            if [[ "$R2_COMPOSE_PROJECT" =~ $project_pattern ]]; then
                preserved_project=$R2_COMPOSE_PROJECT
            fi
            printf "保留 R2 現場 %s（%s）\n" "$preserved_project" "$state" >&2
        fi
        exit "$status"
    ' EXIT
    trap 'exit 130' INT
    trap 'exit 143' TERM

    if [[ -e "$state" || -L "$state" ]]; then
        [[ -d "$state" && ! -L "$state" && -f "$credentials" && ! -L "$credentials" ]] ||
            fail "$selector/$db 缺少有效的本機識別與憑證"
        [[ "$mode" == init ]] || fail 'snapshot 必須使用全新專案'
        {
            IFS= read -r R2_COMPOSE_PROJECT
            IFS= read -r R2_ADMIN_PASSWORD
            IFS= read -r R2_MIGRATOR_PASSWORD
            IFS= read -r R2_APP_PASSWORD
            if [[ "$db" == collie || "$db" == airedale ]]; then
                IFS= read -r R2_VAULT_PASSWORD || fail '舊版或不完整的 vault 憑證，請使用新的 R2_PROJECT'
            fi
        } < "$credentials"
    else
        mkdir "$state"
        fresh=1
        R2_COMPOSE_PROJECT="airedale-r2-$selector-$db-$(openssl rand -hex 8)"
        R2_ADMIN_PASSWORD=$(openssl rand -hex 32)
        R2_MIGRATOR_PASSWORD=$(openssl rand -hex 32)
        R2_APP_PASSWORD=$(openssl rand -hex 32)
        if [[ "$db" == collie || "$db" == airedale ]]; then
            R2_VAULT_PASSWORD=$(openssl rand -hex 32)
        fi
        {
            printf '%s\n' "$R2_COMPOSE_PROJECT" "$R2_ADMIN_PASSWORD" \
                "$R2_MIGRATOR_PASSWORD" "$R2_APP_PASSWORD"
            if [[ "$db" == collie || "$db" == airedale ]]; then
                printf '%s\n' "$R2_VAULT_PASSWORD"
            fi
        } > "$credentials"
    fi
    [[ "$R2_COMPOSE_PROJECT" =~ $project_pattern &&
       "$R2_ADMIN_PASSWORD" =~ ^[0-9a-f]{64}$ &&
       "$R2_MIGRATOR_PASSWORD" =~ ^[0-9a-f]{64}$ &&
       "$R2_APP_PASSWORD" =~ ^[0-9a-f]{64}$ ]] || fail '本機識別或憑證格式錯誤'
    if [[ "$db" == collie || "$db" == airedale ]]; then
        [[ "$R2_VAULT_PASSWORD" =~ ^[0-9a-f]{64}$ ]] || fail 'vault 憑證格式錯誤'
        [[ "$R2_VAULT_PASSWORD" != "$R2_ADMIN_PASSWORD" &&
           "$R2_VAULT_PASSWORD" != "$R2_MIGRATOR_PASSWORD" &&
           "$R2_VAULT_PASSWORD" != "$R2_APP_PASSWORD" ]] || fail 'vault 必須使用獨立憑證'
    fi

    export R2_COMPOSE_PROJECT R2_ADMIN_PASSWORD R2_MIGRATOR_PASSWORD R2_APP_PASSWORD R2_VAULT_PASSWORD
    export R2_DB="$db" R2_MIGRATION_FILE="$root/services/$service/db/migrations/V1__init.sql"
    volume="${R2_COMPOSE_PROJECT}_pgdata"
    network="${R2_COMPOSE_PROJECT}_default"
    printf 'R2_PROJECT=%s 服務=%s 專案=%s 卷=%s\n' "$selector" "$service" "$R2_COMPOSE_PROJECT" "$volume"

    compose config --quiet
    volume_name=$(docker volume ls --filter "name=$volume" --format '{{.Name}}')
    network_name=$(docker network ls --filter "name=$network" --format '{{.Name}}')
    project_containers=$(docker ps -aq --filter "label=com.docker.compose.project=$R2_COMPOSE_PROJECT")
    if (( fresh )); then
        [[ -z "$volume_name" && -z "$network_name" && -z "$project_containers" ]] ||
            fail '新專案資源名稱已存在'
        docker volume create --driver local --label "io.airedale.r2.project=$R2_COMPOSE_PROJECT" \
            --label "io.airedale.r2.db=$db" "$volume" >/dev/null
    else
        [[ "$volume_name" == "$volume" ]] || fail '既有專案找不到原始卷'
    fi

    volume_info=$(docker volume inspect --format '{{.Driver}}|{{len .Options}}|{{index .Labels "io.airedale.r2.project"}}|{{index .Labels "io.airedale.r2.db"}}' "$volume")
    [[ "$volume_info" == "local|0|$R2_COMPOSE_PROJECT|$db" ]] || fail '卷的識別或設定不符'
    if [[ -n "$network_name" ]]; then
        network_project=$(docker network inspect --format '{{index .Labels "io.airedale.r2.project"}}' "$network")
        [[ "$network_name" == "$network" && "$network_project" == "$R2_COMPOSE_PROJECT" ]] ||
            fail '網路的識別不符'
    fi

    db_container=$(docker ps -aq --filter "label=com.docker.compose.project=$R2_COMPOSE_PROJECT" \
        --filter 'label=com.docker.compose.service=db')
    attached=$(docker ps -aq --filter "volume=$volume")
    [[ "$db_container" == "$attached" && "$db_container" != *$'\n'* ]] || fail '卷已由其他容器使用'
    if [[ -n "$db_container" ]]; then
        container_info=$(docker container inspect --format '{{.Config.Image}}|{{index .Config.Labels "io.airedale.r2.project"}}|{{range .Mounts}}{{if eq .Destination "/var/lib/postgresql/data"}}{{.Type}}:{{.Name}}{{end}}{{end}}' "$db_container")
        [[ "$container_info" == "postgres:16.11-alpine|$R2_COMPOSE_PROJECT|volume:$volume" ]] ||
            fail '既有 PostgreSQL 容器設定不符'
    fi
    flyway_running=$(docker ps -q --filter "label=com.docker.compose.project=$R2_COMPOSE_PROJECT" \
        --filter 'label=com.docker.compose.service=flyway')
    [[ -z "$flyway_running" ]] || fail '同專案 Flyway 仍在執行'

    if (( ! fresh )); then
        # Prevent the image entrypoint from initializing a damaged or empty
        # existing volume. This inspection mounts only the identified volume.
        docker run --rm --network none --read-only \
            --label "io.airedale.r2.project=$R2_COMPOSE_PROJECT" \
            --mount "type=volume,source=$volume,target=/var/lib/postgresql/data,readonly,volume-nocopy" \
            --entrypoint /bin/sh postgres:16.11-alpine \
            -ec 'test "$(cat "$PGDATA/PG_VERSION")" = 16 && test -s "$PGDATA/global/pg_control"' ||
            fail '既有卷缺少 PostgreSQL 16 的資料目錄'
    fi

    compose up -d --no-build --no-recreate --no-deps --wait --wait-timeout 120 db
    published=$(compose port db 5432)
    [[ "$published" =~ ^127\.0\.0\.1:([0-9]+)$ ]] || fail 'PostgreSQL 連接埠必須位於 loopback'
    app_dsn="postgres://${db}_app:$R2_APP_PASSWORD@$published/$db?sslmode=disable"

    catalog_state=$(compose exec -T db psql -X --no-password -qAt -v ON_ERROR_STOP=1 \
        --username postgres --dbname "$db" < "$deployment/preflight.sql")
    case "$catalog_state" in
        empty)
            (( fresh )) || fail '既有卷缺少 Flyway 歷史'
            compose run -T --no-deps flyway migrate
            ;;
        history)
            (( ! fresh )) || fail '新庫出現既有 Flyway 歷史'
            ;;
        unmanaged) fail '無 Flyway 歷史的非空資料庫' ;;
        wrong-postgres) fail 'PostgreSQL 版本不符' ;;
        *) fail '無法辨識資料庫狀態' ;;
    esac
    compose run -T --no-deps flyway validate

    dbcheck() (
        cd "$root/services/dbcheck"
        unset GOROOT
        DATABASE_URL="$app_dsn" GOWORK=off "$go_bin" run ./cmd/dbcheck "$1" "$db" "$2"
    )

    manifest="$root/services/$service/db/manifest.json"
    if [[ "$mode" == snapshot ]]; then
        candidate="$state/manifest.json"
        dbcheck snapshot "$candidate"
        [[ -s "$candidate" ]] || fail 'snapshot 未產生 manifest'
        dbcheck verify "$candidate"
        [[ ! -L "$manifest" && ( ! -e "$manifest" || -f "$manifest" ) ]] || fail 'manifest 路徑不符'
        mv "$candidate" "$manifest"
        printf '%s manifest 已更新\n' "$service"
    else
        dbcheck verify "$manifest"
    fi
    printf '%s 驗庫通過\n' "$service"
)

for service in "${services[@]}"; do
    init_database "$service"
done
