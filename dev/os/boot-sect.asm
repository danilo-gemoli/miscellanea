; Simple boot sector that does nothing

loop:
    jmp loop

times 510-($-$$) db 0
dw 0xaa55