; Can't set ds directly
mov bx, 0x7c0
mov ds, bx

mov bx, xchar
mov cx, 1
call print

jmp $

xchar: db "X", 0

%include "print-lib.asm"

times 510-($-$$) db 0
dw 0xaa55