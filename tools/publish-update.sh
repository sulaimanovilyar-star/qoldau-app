#!/usr/bin/env bash
# Публикация версии для автообновления: tools/publish-update.sh <папка-результата release.sh> "что нового"
# Кладёт qoldau.exe, qoldau.exe.sig и latest.json в ветку «updates» репозитория и отправляет на GitHub.
# В ветке хранится только последняя версия (история ветки перезаписывается), чтобы репозиторий не раздувался.
set -euo pipefail
OUT="$(cd "$1" && pwd)"; NOTES="${2:-}"
cd "$(dirname "$0")/.."
VER="$(cat "$OUT/VERSION")" # пишет tools/release.sh
REMOTE="$(git remote get-url origin)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
cd "$TMP"
git init -q -b updates
cp "$OUT/qoldau.exe" "$OUT/qoldau.exe.sig" .
python3 -c "import json,sys; json.dump({'version': sys.argv[1], 'notes': sys.argv[2]}, open('latest.json','w'), ensure_ascii=False)" "$VER" "$NOTES"
git add -A
git -c user.name="Qoldau release" -c user.email="release@qoldau.local" commit -q -m "Версия $VER"
git push -q -f "$REMOTE" updates
echo "Опубликована версия $VER в ветку updates"
