%ifndef PRINT_LIB
%define PRINT_LIB

; Print a \0 terminated string referenced by bx
; If cx == 1 print a NL
;
; Example:
;   mov bx, str
;   mov cx, 1
;   call print
;   str: "foobar", 0
print:
    pusha
    mov ah, 0x0e

print_start:
    cmp [bx], 0
    je print_nl
    mov al, [bx]
    int 0x10
    add bx, 0x01
    jmp print_start
    
print_nl:
    cmp cx, 1
    jne print_end
    mov al, 0x0a
    int 0x10
    mov al, 0x0d
    int 0x10

print_end:
    popa
    ret

; Print the number in dx in HEX
; If cx == 1 print a NL
; This routine uses the stack, make sure it was set correctly.
;
; Example:
;   mov dx, 0xabcd
;   mov cx, 1
;   call print_hex
print_hex:
    pusha
    push cx
    push dx
    ; Index for HEX_OUT
    mov bx, 0
    ; Shift by this many bits
    mov cx, 0 

print_hex_loop_start:
    cmp cx, 0x10
    je print_hex_end

    ; Move the initial dx value into ax
    push bp
    mov bp, sp
    mov ax, [ss:bp+2]
    pop bp

    shl ax, cl
    shr ax, 0xc

    call print_hex_determine_value
    mov ax, dx
    call print_hex_set_out

    add bx, 0x1
    add cx, 0x4
    jmp print_hex_loop_start

print_hex_determine_value:
    cmp al, 0xa
    jl print_hex_determine_num
    jmp print_hex_determine_letter

print_hex_determine_value_done:
    ret

print_hex_determine_num:
    mov dx, '0'
    add dl, al
    jmp print_hex_determine_value_done

print_hex_determine_letter:
    sub al, 0xa
    mov dx, 'a'
    add dl, al
    jmp print_hex_determine_value_done

; value al - index cx
print_hex_set_out:
    pusha
    push bp
    mov bp, HEX_OUT
    add bp, 0x0002
    add bp, bx
    mov [bp], al
    pop bp
    popa
    ret

print_hex_end:
    pop dx
    pop cx
    mov bx, HEX_OUT
    call print
    popa
    ret

HEX_OUT: db '0x0000', 0

%endif
