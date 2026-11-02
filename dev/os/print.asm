; Print a string

[org 0x7c00]
mov bp, 0x8000

mov bx, STR_1
mov cx, 1
call print

mov dx, 0xabcd
mov cx, 1
call print_hex

mov bx, STR_2
mov cx, 1
call print

jmp $

STR_1: db 'foo', 0
STR_2: db 'bar', 0

%include "print-lib.asm"

times 510-($-$$) db 0
dw 0xaa55