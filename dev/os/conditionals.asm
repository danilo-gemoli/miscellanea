mov ah, 0x0e

; Starting val
mov bx, 0x41

; Print C
mov al, 0x43

; <= 4
cmp bx, 0x04
jle achar    

; < 40
cmp bx, 0x40
jl bchar

jmp print_char

; Print A
achar:
    mov al, 0x41
    jmp print_char

; Print B
bchar:
    mov al, 0x42

print_char:
    int 0x10

jmp $

times 510-($-$$) db 0
dw 0xaa55