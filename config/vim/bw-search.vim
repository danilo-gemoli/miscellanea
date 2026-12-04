" ^ and $ pin the first and last fuzzy characters to the line boundaries.
function! s:FuzzyMatches(rows, query) abort
  let head = a:query[0] ==# '^'
  " A trailing dollar is an anchor unless escaped by an odd number of backslashes.
  let tail = a:query =~# '\%(^\|[^\\]\)\%(\\\\\)*\$$'
  let body = strpart(a:query, head, strlen(a:query) - head - tail)
  let needle = tolower(substitute(body, '\\\([\\^$]\)', '\1', 'g'))
  if head && tail && strchars(needle) <= 1
    " For ^$ and ^x$, both boundaries must belong to the very same match.
    return filter(copy(a:rows), {_, row -> row.folded ==# needle})
  endif
  if empty(needle) | return a:rows | endif
  let hits = a:rows
  let opts = {'key': 'folded'}
  if head || tail
    let first = strcharpart(needle, 0, 1)
    let last = strcharpart(needle, strchars(needle) - 1)
    let hits = filter(copy(hits), {_, row -> (!head || row.folded[:strlen(first)-1] ==# first)
          \ && (!tail || row.folded[-strlen(last):] ==# last)})
    let opts.matchseq = 1
  endif
  return matchfuzzy(hits, needle, opts)
endfunction

function! s:Show(rows, query, mode) abort
  let hint = '(no matches)'
  if a:mode ==# 'regex'
    try
      let hits = empty(a:query) ? a:rows : filter(copy(a:rows), {_, row -> row.text =~? a:query})
    catch /^Vim\%((\a\+)\)\=:E/
      let hits = []
      let hint = '(invalid regex)'
    endtry
  else
    let hits = s:FuzzyMatches(a:rows, a:query)
  endif
  let labels = empty(hits) ? [hint] : map(copy(hits), {_, row -> printf('%5d  %s', row.nr, row.text)})
  call setline(1, labels)
  if len(labels) < line('$')
    call deletebufline('%', len(labels) + 1, '$')
  endif
  call cursor(1, 1)
  return hits
endfunction

function! s:ReadKey() abort
  if has('patch-9.1.1068')
    " Read Meta explicitly so Alt-B/F stay distinct from typed â/æ.
    let key = getcharstr(-1, {'simplify': 0})
    if key ==# "\<*M-b>" | return "\<Esc>b" | endif
    if key ==# "\<*M-f>" | return "\<Esc>f" | endif
    if and(getcharmod(), 8 + 16) | return '' | endif
    if getcharmod() != 0
      " Let Vim apply its usual simplification to other modified keys.
      call feedkeys(key, 'in')
      let key = getcharstr()
    endif
  else
    let key = getcharstr()
  endif
  " Keep terminal Alt+letter together so an unbound chord cannot edit or cancel.
  if key ==# "\<Esc>"
    return getcharstr(1) =~# '^[ -~]$' ? key . getcharstr() : ''
  endif
  return key
endfunction

function! s:Prompt(mode, left, right) abort
  " Keep the prompt on one screen row so we can position Vim's native cursor.
  let other = a:mode ==# 'fuzzy' ? 'regex' : 'fuzzy'
  let prefix = 'XSearch (Tab to switch to ' . other . ', Ctrl-C to exit) [' . a:mode . ']> '
  if &columns < strdisplaywidth(prefix) + 4
    let prefix = 'XSearch (Tab: ' . other . ', ^C: exit) [' . a:mode . ']> '
  endif
  if &columns < strdisplaywidth(prefix) + 4
    let prefix = &columns > 23 ? 'XSearch (Tab) ' . a:mode . '> ' : a:mode . '> '
  endif
  let room = max([0, &columns - strdisplaywidth(prefix) - 1])
  let left = a:left
  if strdisplaywidth(left) > room
    let left = strcharpart(left, max([0, strchars(left) - room]))
    while strdisplaywidth(left) > room
      let left = strcharpart(left, 1)
    endwhile
  endif
  let before = prefix . left
  echo before . printf('%.*S', room - strdisplaywidth(left), a:right)
  if !empty(a:right)
    " Reprint up to the insertion point without erasing the suffix.
    echon "\r" . before
  endif
endfunction

function! s:Pick(rows) abort
  let query = ''
  let pos = 0
  let mode = 'fuzzy'
  let hits = s:Show(a:rows, query, mode)
  while 1
    let left = strcharpart(query, 0, pos)
    let right = strcharpart(query, pos)
    redraw
    call s:Prompt(mode, left, right)
    let key = s:ReadKey()
    if key ==# "\<C-C>"
      return 0
    elseif key ==# "\<Tab>"
      let mode = mode ==# 'fuzzy' ? 'regex' : 'fuzzy'
      let hits = s:Show(a:rows, query, mode)
    elseif key ==# "\<Left>"
      let pos = max([0, pos - 1])
    elseif key ==# "\<Right>"
      let pos = min([strchars(query), pos + 1])
    elseif key ==# "\<Esc>b" || key ==# "\<C-W>"
      if empty(left) | continue | endif
      let left = substitute(left, '\S*\s*$', '', '')
      let pos = strchars(left)
      if key ==# "\<C-W>"
        let query = left . right
        let hits = s:Show(a:rows, query, mode)
      endif
    elseif key ==# "\<Esc>f"
      let pos += strchars(matchstr(right, '^\s*\S*'))
    elseif key ==# "\<C-A>"
      let pos = 0
    elseif key ==# "\<C-E>"
      let pos = strchars(query)
    elseif key ==# "\<CR>"
      if !empty(hits) | return hits[line('.') - 1].nr | endif
    elseif key ==# "\<Down>" || key ==# "\<C-N>"
      call cursor(min([line('$'), line('.') + 1]), 1)
    elseif key ==# "\<Up>" || key ==# "\<C-P>"
      call cursor(max([1, line('.') - 1]), 1)
    elseif key ==# "\<PageUp>" || key ==# "\<PageDown>"
      execute 'normal! ' . key
    elseif key ==# "\<Home>"
      call cursor(1, 1)
    elseif key ==# "\<End>"
      call cursor(line('$'), 1)
    else
      if key ==# "\<BS>" || key ==# "\<C-H>" || key ==# "\x7f"
        if empty(left) | continue | endif
        let pos -= 1
        let query = strcharpart(left, 0, pos) . right
      elseif key ==# "\<Del>"
        if empty(right) | continue | endif
        let query = left . strcharpart(right, 1)
      elseif key ==# "\<C-U>"
        let query = ''
        let pos = 0
      elseif strchars(key) == 1 && key =~# '^[[:print:]]$'
        let query = left . key . right
        let pos += 1
      else
        continue
      endif
      let hits = s:Show(a:rows, query, mode)
    endif
  endwhile
endfunction

function! s:XSearch() abort
  if !exists('*getcharstr') || !exists('*matchfuzzy')
    echoerr 'XSearch requires getcharstr() and matchfuzzy()'
    return
  endif
  let source = bufnr('%')
  let view = winsaveview()
  let hidden = &l:bufhidden
  let rows = map(getline(1, '$'), {i, text -> {'nr': i + 1, 'text': text, 'folded': tolower(text)}})
  let scratch = bufadd('')
  let target = 0
  try
    setlocal bufhidden=hide
    execute 'noautocmd keepalt keepjumps hide buffer' scratch
    setlocal buftype=nofile bufhidden=wipe nobuflisted noswapfile noundofile undolevels=-1 modifiable
    setlocal nonumber norelativenumber nowrap nofoldenable cursorline
    let target = s:Pick(rows)
  catch /^Vim:Interrupt$/
    " Vim may report Ctrl-C as an interrupt instead of a key.
  finally
    execute 'noautocmd keepalt keepjumps buffer' source
    let &l:bufhidden = hidden
    call winrestview(view)
    if bufexists(scratch)
      execute 'silent! noautocmd bwipeout!' scratch
    endif
    redraw
    echo ''
  endtry
  if target
    normal! m'
    call cursor(target, 1)
    normal! zv
  endif
endfunction

command! XSearch call <SID>XSearch()
