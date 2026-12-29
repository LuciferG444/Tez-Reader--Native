#!/bin/sh
# Builds the Windows app and its installer into build/bin. Runs on Linux, a Mac,
# or Windows with Git Bash. The installer needs NSIS and is skipped without it.
set -e
cd "$(dirname "$0")/../.."
mkdir -p build/bin
go run github.com/tc-hib/go-winres@v0.3.3 make --in build/windows/winres.json --arch amd64 --out app/rsrc
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-H windowsgui -s -w" -o build/bin/TezReader-Native.exe ./app
rm -f app/rsrc_windows_amd64.syso
if command -v makensis >/dev/null; then
	makensis -V2 build/windows/setup.nsi
else
	echo "makensis was not found, so no installer was made."
fi
ls -l build/bin
