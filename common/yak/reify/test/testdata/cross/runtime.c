#include <stdio.h>
int puts(const char*s){return 0;}
int printf(const char*f,...){return 0;}
int strcmp(const char*a,const char*b){while(*a && *a==*b){a++;b++;}return (unsigned char)*a-(unsigned char)*b;}
char *strncpy(char*d,const char*s,size_t n){size_t i=0;for(;i<n && s[i];i++)d[i]=s[i];for(;i<n;i++)d[i]=0;return d;}
void *malloc(size_t n){static char heap[65536];static size_t used;void*p=heap+used;used+=(n+15)&~(size_t)15;return p;}
void free(void*p){}
void *memcpy(void*d,const void*s,size_t n){char*a=d;const char*b=s;for(size_t i=0;i<n;i++)a[i]=b[i];return d;}
void *memset(void*d,int c,size_t n){char*a=d;for(size_t i=0;i<n;i++)a[i]=c;return d;}
void __main(void){}
