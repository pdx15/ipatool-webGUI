#!/bin/sh
# ipatool GUI launcher for Linux and macOS.
#
# Starts the web GUI from the folder this script lives in, so the program finds
# tools/ and keeps its library next to itself instead of in the current
# directory.
set -u

cd "$(dirname "$0")" || exit 1

PORT="${IPATOOL_GUI_PORT:-54321}"

echo "======================================================="
echo "         ipatool GUI"
echo "======================================================="
echo

# A second instance cannot bind the port and stops with an error that does not
# say why, so the port is checked first.
port_busy=0
if command -v ss >/dev/null 2>&1; then
    ss -ltn 2>/dev/null | grep -q ":$PORT " && port_busy=1
elif command -v netstat >/dev/null 2>&1; then
    netstat -ltn 2>/dev/null | grep -q ":$PORT " && port_busy=1
fi

if [ "$port_busy" = "1" ]; then
    echo "[ERROR] Port $PORT is already in use."
    echo
    echo "Another instance of ipatool GUI (or another program) is already"
    echo "listening on it. Close it, or start this one on another port:"
    echo
    echo "    IPATOOL_GUI_PORT=54322 $0"
    echo
    exit 1
fi

if [ -x ./ipatool ]; then
    binary=./ipatool
elif [ -x ./bin/ipatool ]; then
    binary=./bin/ipatool
elif command -v ipatool >/dev/null 2>&1; then
    binary=ipatool
else
    echo "[ERROR] ipatool was not found."
    echo "Keep this script next to the ipatool binary or add ipatool to PATH."
    exit 1
fi

echo "Starting $binary gui --port $PORT"
echo

"$binary" gui --port "$PORT"
status=$?

if [ "$status" -ne 0 ]; then
    echo
    echo "======================================================="
    echo " An error occurred (exit code: $status)"
    echo " Read the output above for details."
    echo "======================================================="
fi

exit "$status"
