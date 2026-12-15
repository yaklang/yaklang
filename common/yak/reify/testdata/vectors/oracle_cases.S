/* GNU assembler, Linux SysV AMD64. Each case is a named, sized ELF symbol. */
.intel_syntax noprefix
.text
.macro start name
.globl \name
.type \name, @function
\name:
.endm
.macro finish name
.size \name, .-\name
.endm

start f_jcc
    test edi, edi
    je .Lfirst
    xor ecx, ecx
    jmp .Lsecond
.Lfirst:
    test esi, esi
    je .Ltarget
.Lsecond:
    jne .Ltarget
    mov eax, 1
    ret
.Ltarget:
    xor eax, eax
    ret
finish f_jcc

start f_sign
    mov eax, 0x80000000
    cmp eax, 1
    js .Lnegative
    xor eax, eax
    ret
.Lnegative:
    mov eax, 1
    ret
finish f_sign

start f_carry
    mov ecx, 0
    cmp edi, esi
    inc ecx
    jb .Lbelow
    xor eax, eax
    ret
.Lbelow:
    mov eax, 1
    ret
finish f_carry

start f_shift
    mov eax, 1
    shl eax, 32
    ret
finish f_shift

start f_rep
    mov rcx, rdx
    rep movsb
    ret
finish f_rep

start f_div0
    xor edx, edx
    mov eax, 7
    xor ecx, ecx
    div ecx
    ret
finish f_div0

start f_div0_64
    xor rdx, rdx
    mov rax, 7
    xor rcx, rcx
    div rcx
    ret
finish f_div0_64

start f_divovf
    mov eax, 0x80000000
    mov edx, -1
    mov ecx, -1
    idiv ecx
    ret
finish f_divovf
.section .note.GNU-stack,"",@progbits
