[org 0x7c00]

; BIOS store boot drive into DL
mov [BOOT_DRIVE], dl

mov bp, 0x9000
mov sp, bp

mov dl, [BOOT_DRIVE]     ; drive 0-based
mov ch, 0                ; cilinder 0-based
mov dh, 0                ; head 0-base
mov cl, 2                ; starting sector
mov al, 1                ; how many sectors
mov bx, 0x7e00           ; destination
call read_disk

mov cx, 0
call print

mov dl, [BOOT_DRIVE]     ; drive 0-based
mov ch, 0                ; cilinder 0-based
mov dh, 0                ; head 0-base
mov cl, 3                ; starting sector
mov al, 1                ; how many sectors
mov bx, 0x7e00           ; destination
call read_disk

mov cx, 1
call print

jmp $

%include "print-lib.asm"
%include "io-lib.asm"

BOOT_DRIVE: db 0

times 510-($-$$) db 0
dw 0xaa55

db 'hello ', 0
times 505 db 0xda

db 'world!!!', 0
times 503 db 0xfa
