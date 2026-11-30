if [ -z $BASH_INIT_KUBE ]; then
    pathmunge "$HOME/dev/hack/farms/scripts"
    pathmunge "$src/github.com/danilo-gemoli/miscellanea/config/kubectl/plugins"
    export BASH_INIT_KUBE=1
fi