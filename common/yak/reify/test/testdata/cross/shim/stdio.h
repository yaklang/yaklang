#ifndef REIFY_STDIO_H
#define REIFY_STDIO_H
typedef __SIZE_TYPE__ size_t;
#ifndef NULL
#define NULL ((void *)0)
#endif
int printf(const char *, ...);
int fprintf(void *, const char *, ...);
int puts(const char *);
int sprintf(char *, const char *, ...);
int snprintf(char *, size_t, const char *, ...);
#endif
