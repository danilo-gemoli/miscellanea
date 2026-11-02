; A boot sector that prints a message on the screen by using the BIOS routines

; Boot sector is loaded at this addr by the BIOS
[org 0x7c00]

mov ah, 0x0e
mov al, 'f'
int 0x10
mov al, 'o'
int 0x10
mov al, 'o'
int 0x10

; Decomment these in case [org ...] is removed
; mov bx, 0x7c00
; add bx, xchar
; mov al, [bx]

mov al, [xchar]
int 0x10

jmp $

xchar:
    db 'X'

times 510-($-$$) db 0

dw 0xaa55