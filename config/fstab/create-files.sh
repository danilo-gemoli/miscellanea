#!/bin/bash

set -euo pipefail

lines=$(cat /etc/fstab | awk 'BEGIN { PRINT_LINE = 0 } PRINT_LINE == 1 { print } /# Custom entries/ { PRINT_LINE = 1 }')

while read record; do
   src=$(awk '{ print $1 }' <<<"$record")
   dst=$(awk '{ print $2 }' <<<"$record")
   file_type=$(stat --format='%F' "$src")

   case "$file_type" in
      "regular file")
         if [ ! -f "$dst" ]; then
            base=$(dirname "$dst")
            [ ! -d "$base" ] && mkdir -p "$base" 
            echo "creating file $dst"
            touch "$dst"
        fi
        ;;

      "directory")
         if [ ! -d "$dst" ]; then
            echo "creating dir $dst"
            mkdir -p "$dst" 
        fi
        ;;

      *)
         echo "file type $file_type of $src is unsupported" 
         exit 1
         ;;
    esac
done <<<"$lines"
