"""""""""""""
" Clipboard "
"""""""""""""
" Wayland clipboard provider for Vim 9.2.
let s:wl_cache = {}

function! s:JobSucceeded(job) abort
    while job_status(a:job) ==# 'run'
        sleep 5m
    endwhile
    let l:info = job_info(a:job)
    return l:info.status ==# 'dead' && l:info.exitval == 0 && empty(l:info.termsig)
endfunction

function! s:WlCopy(reg, type, lines) abort
    let l:wire = a:lines + (a:type ==# 'V' ? [''] : [])
    let l:primary = a:reg ==# '*' ? ['--primary'] : []
    let s:wl_cache[a:reg] = []

    " wl-copy also spools stdin internally. Keep its buffer on Linux shared memory.
    let l:job = job_start(['wl-copy', '--sensitive', '--type', 'text/plain'] + l:primary,
          \ {'in_io': 'pipe', 'out_io': 'null', 'err_io': 'null', 'env': {'TMPDIR': '/dev/shm'}})
    if job_status(l:job) !=# 'run'
        throw 'wl-copy failed'
    endif
    try
        " Blobs distinguish embedded NUL bytes from the LF between register lines.
        call ch_sendraw(l:job, str2blob(l:wire))
    finally
        call ch_close_in(l:job)
    endtry
    if !s:JobSucceeded(l:job)
        throw 'wl-copy failed'
    endif

    " Preserve Vim's selection type, including blockwise selections.
    let s:wl_cache[a:reg] = [l:wire, a:type]
endfunction

function! s:WlPaste(reg) abort
    let l:primary = a:reg ==# '*' ? ['--primary'] : []
    let l:job = job_start(['wl-paste', '--no-newline', '--type', 'text'] + l:primary,
          \ {'in_io': 'null', 'out_io': 'pipe', 'out_mode': 'raw', 'err_io': 'null', 'drop': 'never'})

    " Drain stdout to EOF, including data buffered after the child exits.
    let l:data = 0z
    while index(['open', 'buffered'], ch_status(l:job, {'part': 'out'})) >= 0
        let l:chunk = ch_readblob(l:job)
        if !empty(l:chunk)
            let l:data += l:chunk
        endif
    endwhile
    if !s:JobSucceeded(l:job)
        let s:wl_cache[a:reg] = []
        return ['v', []]
    endif
    let l:wire = empty(l:data) ? [''] : blob2str(l:data, {'encoding': 'none'})

    let l:cached = get(s:wl_cache, a:reg, [])
    if !empty(l:cached) && l:cached[0] ==# l:wire
        let l:type = l:cached[1]
    else
        let s:wl_cache[a:reg] = []
        let l:type = len(l:wire) > 1 && l:wire[-1] ==# '' ? 'V' : 'v'
    endif
    if l:type ==# 'V'
        call remove(l:wire, -1)
    endif
    return [l:type, l:wire]
endfunction

let v:clipproviders['wl-clipboard'] = {
      \ 'available': {-> has('job') && has('channel') && !empty($WAYLAND_DISPLAY)
      \                  && executable('wl-copy') && executable('wl-paste')},
      \ 'copy': {
      \     '+': function('s:WlCopy'),
      \     '*': function('s:WlCopy'),
      \ },
      \ 'paste': {
      \     '+': function('s:WlPaste'),
      \     '*': function('s:WlPaste'),
      \ },
      \ }

set clipmethod^=wl-clipboard
set clipboard=unnamedplus
