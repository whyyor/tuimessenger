#!/bin/sh
# Fails unless the binary was built with the Go version on go.mod's toolchain line.
set -eu
want=$(awk '$1 == "toolchain" { print $2 }' "$(dirname "$0")/../go.mod")
got=$(go version "$1" | awk '{ print $NF }')
if [ -z "$want" ] || [ "$got" != "$want" ]; then
  echo "$1 was built with ${got:-?}, but go.mod's toolchain is ${want:-missing}"
  exit 1
fi
echo "built with $got"
