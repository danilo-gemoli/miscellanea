#!/bin/bash

SCRIPT_DIR=$( cd -- "$( dirname -- "${BASH_SOURCE[0]}" )" &> /dev/null && pwd )

sources="$SCRIPT_DIR/dirs-to-backup"
dst_base='/run/media/dgemoli/sandisk/backup'

while read src;
do
    dst_suffix="$(dirname "$src")"
    dst="$(printf '%s%s' "$dst_base" "$dst_suffix")"

    if [ ! -d "$dst" ]; then
        # echo "mkdir $dst"
        mkdir -p "$dst"
    fi

    # echo "$src -> $dst"
    rsync -rP "$src" "$dst"
done <"$sources"