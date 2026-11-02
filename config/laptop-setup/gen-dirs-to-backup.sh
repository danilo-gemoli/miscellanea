#!/bin/bash

SCRIPT_DIR=$( cd -- "$( dirname -- "${BASH_SOURCE[0]}" )" &> /dev/null && pwd )

cat <<EOF >"$SCRIPT_DIR/dirs-to-backup"
$HOME/.vim
$HOME/.kube
$HOME/.aws
$HOME/.ssh
$HOME/dev/config
$HOME/dev/ebooks
$HOME/.bash_aliases
$HOME/.git-credentials
$HOME/sdk/go1.25.5
$HOME/.cache/ccache
$HOME/.cache(1)/ccache
$HOME/Documents
$HOME/Pictures
$HOME/dev/src/git.kernel.org/linux-stable/
$HOME/dev/src/github.com/danilo-gemoli
$HOME/dev/src/gitlab.cee.redhat.com/dgemoli
$HOME/dev/src/github.com/crossplane
$HOME/dev/src/github.com/crossplane-contrib
$HOME/dev/src/github.com/chriskempson
$HOME/dev/src/github.com/nordtheme
EOF

find "$HOME/dev/workbench" -mindepth 1 -maxdepth 1 \
  | grep -vP "($devworkbench/fedora-csb|$devworkbench/bare-metal-programming)" >>"$SCRIPT_DIR/dirs-to-backup"