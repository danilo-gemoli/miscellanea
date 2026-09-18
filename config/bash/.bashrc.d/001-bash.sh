if [ -z $BASH_INIT_BASH ]; then
    export EDITOR="vim"
    export BASH_INIT_BASH=1
fi

if (( EUID == 0 )); then
    PS1='\W \[\e[31m\]#\[\e[0m\] '
else
    PS1='\W \[\e[32m\]\$\[\e[0m\] '
fi

# Switch Directory
function sd() {
    selected="$(find $PWD -maxdepth 5 -type d | fzf --exact --exit-0)"
    [ $? -eq 0 ] && cd "$selected"
}

export -f sd

alias xp='wl-paste -n'
alias xc='wl-copy'
alias vim='vimx'
