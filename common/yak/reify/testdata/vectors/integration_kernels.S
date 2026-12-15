/* Linux amd64 SysV, leaf functions, AT&T syntax. */
.text
.macro FUNC name
.globl \name
.type \name, @function
\name:
.endm
.macro END name
.size \name, .-\name
.endm

FUNC r_entry
    addl $1, %edi
    cmpl $3, %edi
    jb r_entry
    movl %edi, %eax
    ret
END r_entry

FUNC r_swap
    testl %edi, %edi
    je .Lpack
.Lswap:
    movl %esi, %eax
    movl %edx, %esi
    movl %eax, %edx
    subl $1, %edi
    jne .Lswap
.Lpack:
    movl %esi, %eax
    shlq $32, %rax
    movl %edx, %edx
    orq %rdx, %rax
    ret
END r_swap

FUNC r_overlap
    movq $0, -16(%rsp)
    testl %edi, %edi
    je .Lread
    movl $1, -12(%rsp)
.Lread:
    movq -16(%rsp), %rax
    ret
END r_overlap

FUNC r_flags
    movq $0, (%rdx)
    cmpl %esi, %edi
    incl %edi
    jae .Lno
    movl %edi, 4(%rdx)
.Lno:
    movq (%rdx), %rax
    ret
END r_flags

FUNC r_latches
    movq $0, (%rdx)
    movl $9, %eax
.Lhead:
    testl %esi, %esi
    je .Ldone
    subl $1, %esi
    testl $1, %edi
    je .Lminus
    shrl $1, %edi
    addl $1, %eax
    movl %eax, 4(%rdx)
    jmp .Lhead
.Lminus:
    shrl $1, %edi
    subl $2, %eax
    movl %eax, (%rdx)
    jmp .Lhead
.Ldone:
    ret
END r_latches
.section .note.GNU-stack,"",@progbits
