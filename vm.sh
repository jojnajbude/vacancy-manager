#!/usr/bin/env bash
# Команди проєкту: ./vm.sh setup | dev | build | run | parse | parse-dry
set -euo pipefail
cd "$(dirname "$0")"
export PROJECT_ROOT="$PWD"

need() {
  command -v "$1" >/dev/null 2>&1 || { echo "Не знайдено $1. Встанови: brew install $2"; exit 1; }
}

ensure_deps() {
  need go go; need npm node; need python3 python
  [ -f backend/go.sum ] || (cd backend && go mod tidy)
  [ -d frontend/node_modules ] || (cd frontend && npm install)
  python3 -c "import certifi" 2>/dev/null || python3 -m pip install -q -r parsers/requirements.txt || true
  [ -f .env ] || cp .env.example .env
}

case "${1:-dev}" in
  setup)      # залежності (один раз)
    (cd backend && go mod tidy)
    (cd frontend && npm install)
    python3 -m pip install -r parsers/requirements.txt
    ;;
  dev)        # бекенд :8080 + Vite :5173 → відкривай http://localhost:5173
    ensure_deps
    trap 'kill 0' INT TERM EXIT
    (sleep 6; command -v open >/dev/null && open http://localhost:5173) &
    (cd backend && go run .) &
    (cd frontend && npm run dev) &
    wait
    ;;
  build)      # один бінарник, що віддає API та інтерфейс
    ensure_deps
    (cd frontend && npm run build)
    (cd backend && go build -o ../bin/vacancy-manager .)
    ;;
  run)        # зібрати й запустити → http://localhost:8080
    "$0" build
    ./bin/vacancy-manager
    ;;
  parse)      # запустити парсери вручну (бекенд має працювати)
    python3 parsers/run.py --api "http://127.0.0.1:${PORT:-8080}"
    ;;
  parse-dry)  # подивитися, що знаходять парсери, без запису в базу
    shift; python3 parsers/run.py --dry-run "$@"
    ;;
  *)
    echo "Використання: ./vm.sh setup | dev | build | run | parse | parse-dry [--source dou]"
    ;;
esac
