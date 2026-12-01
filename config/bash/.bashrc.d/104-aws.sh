if [ -z $BASH_INIT_AWS ]; then
    # Shell commands completion: https://docs.aws.amazon.com/cli/v1/userguide/cli-configure-completion.html#cli-command-completion-linux
    complete -C aws_completer aws
    export BASH_INIT_AWS=1
fi
