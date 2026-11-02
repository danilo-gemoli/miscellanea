%ifndef IO_LIB
%define IO_LIB

; Read sectors from a disk
; Parameters:
;   DL: drive num 0-based
;   CH: cilinder num 0-based
;   DH: head 0-based
;   CL: starting sector 1-based
;   AL: how many sectors are going to be read
;   BX: store data at this address. BIOS resolves it this way [es:bx]
read_disk:
    pusha

    ; Later on we have to check whether the number of sectors returned
    ; matches what we have requested
    push ax

    ; BIOS read sector func
    mov ah, 0x02
    int 0x13
    ; If the carry flag is set, we have an error
    jc disk_error

    pop cx
    cmp al, cl
    jne disk_error_sectors_mismatch

read_disk_done:
    popa
    ret

disk_error:
    mov bx, DISK_ERROR_MSG
    mov cx, 1
    call print
    jmp read_disk_done

disk_error_sectors_mismatch:
    mov bx, DISK_ERROR_SECTORS_MSG
    mov cx, 1
    call print
    jmp read_disk_done

DISK_ERROR_MSG: db "Read error", 0
DISK_ERROR_SECTORS_MSG: db "Failed to read sectors", 0

%include "print-lib.asm"

%endif