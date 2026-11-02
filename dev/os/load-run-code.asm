[org 0x7c00]

; BIOS store boot drive into DL
mov [BOOT_DRIVE], dl

mov bp, 0x9000
mov sp, bp

mov dl, [BOOT_DRIVE]     ; drive 0-based
mov ch, 0                ; cilinder 0-based
mov dh, 0                ; head 0-based
mov cl, 2                ; starting sector
mov al, 1                ; how many sectors
mov bx, 0x7e00           ; destination = 0x7c00 + 0x0200 (512 in hex)
call read_disk

jmp exe

continue:
    mov dl, [BOOT_DRIVE]     ; drive 0-based
    mov ch, 0                ; cilinder 0-based
    mov dh, 0                ; head 0-based
    mov cl, 3                ; starting sector
    mov al, 1                ; how many sectors
    mov bx, 0x8000           ; destination
    call read_disk

    jmp exe2

%include "print-lib.asm"
%include "io-lib.asm"

BOOT_DRIVE: db 0

times 510-($-$$) db 0
dw 0xaa55

exe:
    mov bx, MSG
    mov cx, 1
    call print
    jmp continue

MSG: db "foobar1", 0
times 512-($-exe) db 0

exe2:
    mov bx, MSG2
    mov cx, 1
    call print
    jmp $

MSG2: db "foobar2", 0
times 512-($-exe2) db 0