#!/usr/bin/env bash
# Сборка версии: tools/release.sh 1.1.0 <папка-результата>
# Нужен QOLDAU_SIGNING_KEY (секретный ключ подписи, base64).
set -euo pipefail
VER="$1"; OUT="$2"
cd "$(dirname "$0")/.."
go test ./...
mkdir -p "$OUT/Qoldau"
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.Version=$VER" -o "$OUT/Qoldau/qoldau.exe" .
go run ./tools/sign "$OUT/Qoldau/qoldau.exe"
cp windows/*.bat windows/INSTRUKCIYA.html "$OUT/Qoldau/"
cp "$OUT/Qoldau/qoldau.exe" "$OUT/qoldau.exe"
mv "$OUT/Qoldau/qoldau.exe.sig" "$OUT/qoldau.exe.sig"
(cd "$OUT" && rm -f qoldau-app-windows.zip && python3 -c "
import zipfile,os
with zipfile.ZipFile('qoldau-app-windows.zip','w',zipfile.ZIP_DEFLATED) as z:
    for f in sorted(os.listdir('Qoldau')): z.write(os.path.join('Qoldau',f))
")
echo "$VER" > "$OUT/VERSION"
echo "Готово: $OUT. Опубликовать для автообновления: tools/publish-update.sh $OUT \"что нового\""
