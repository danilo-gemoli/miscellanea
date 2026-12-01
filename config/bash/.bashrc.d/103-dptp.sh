if [ -z $BASH_INIT_DPTP ]; then
    export BUILD_FARM="$(yq '.contexts[].name' $HOME/.kube/testplatform/test-platform-kubeconfig.yaml)"
    export BUILD_CLUSTERS="$(yq '.contexts[].name' $HOME/.kube/testplatform/test-platform-kubeconfig.yaml | grep build)"
    export BASH_INIT_DPTP=1
fi

alias sm="$repo_danilogemoli_release/hack/secret-manager.sh"
