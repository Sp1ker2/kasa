#!/bin/sh
# Starts the whole project on this computer: the test bank, the server and
# the site. Needs Go, Node 22 and a PostgreSQL database (see README).
#
#   ./dev.sh          start everything; Ctrl+C stops it
#   ./dev.sh demo     the same, and fill an empty database with demo data
#   ./dev.sh built    run the site as it is built for a server, not the
#                     development one that rebuilds on every change
set -eu
cd "$(dirname "$0")"

export DATABASE_URL="${DATABASE_URL:-postgres://kasa:kasa@127.0.0.1:5432/kasa}"

[ -d web/node_modules ] || (cd web && npm ci --no-audit --no-fund)
mkdir -p .run
(cd bank && go build -o ../.run/bank .)
(cd api && go build -o ../.run/kasa ./cmd/kasa)

trap 'kill 0' INT TERM EXIT
BANK_DATA=.run/bank-data.json .run/bank &
.run/kasa &
case " $* " in
*" built "*) (cd web && npm run build && HOST=127.0.0.1 PORT=3000 node .output/server/index.mjs) & ;;
*) (cd web && npm run dev) & ;;
esac

case " $* " in *" demo "*)
  until curl -sf http://127.0.0.1:8300/healthz >/dev/null && curl -sf http://127.0.0.1:8310/healthz >/dev/null; do sleep 0.3; done
  .run/kasa demo || true
  ;;
esac

echo
echo "  Сайт:           http://kasa.localhost:3000"
echo "  Організатор:    http://dakh.kasa.localhost:3000  і  http://jazz.localhost:3000"
echo "  Тестовий банк:  http://bank.localhost:8310"
echo
wait
