if [ -z $BASH_INIT_COMMON ]; then
    source "$HOME/dev/hack/shutils.sh"
    pathmunge "$HOME/dev/hack/go"
    pathmunge "$repo_danilogemoli_miscellanea/hack/bw"
    export PATH
    # export MANPAGER="vim -R -M --not-a-term \
    # -c 'set noswapfile buftype=nofile bufhidden=hide nobuflisted nolist foldcolumn=0 nonumber norelativenumber notermguicolors laststatus=0 | setlocal modifiable | silent! %s/\v(.)\b\ze\1?//eg' \
    # -c 'setlocal filetype=man' \
    # -c 'packadd vim-plugin-ansiesc | AnsiEsc' \
    # -c 'setlocal nomodified nomodifiable readonly' \
    # -c 'nmap <silent> <buffer> q :q<CR>' \
    # -"
    
    export BASH_INIT_COMMON=1
fi

