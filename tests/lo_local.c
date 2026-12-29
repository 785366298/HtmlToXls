/* Only for isolated headless tests where the host disallows AF_UNIX bind.
   Give the single-instance listener a private, unnamed pipe. It has no clients
   and wakes up at close. File reads, document filters and output are untouched. */
#define _GNU_SOURCE
#include <sys/socket.h>
#include <dlfcn.h>
#include <errno.h>
#include <unistd.h>
#include <stdatomic.h>

static atomic_int listener = -1;
static int wakeup[2];
#define REAL(name) ((__typeof__(&name))dlsym(RTLD_NEXT,#name))

int bind(int fd, const struct sockaddr *addr, socklen_t size) {
    int rc = REAL(bind)(fd,addr,size);
    if (rc < 0 && errno == EPERM && addr && addr->sa_family == AF_UNIX &&
        listener == -1 && pipe(wakeup) == 0) {
        listener = fd;
        return 0;
    }
    return rc;
}
int listen(int fd, int backlog) {
    if (fd >= 0 && fd == listener) return 0;
    return REAL(listen)(fd,backlog);
}
int accept(int fd, struct sockaddr *addr, socklen_t *size) {
    if (fd >= 0 && fd == listener) {
        char c;
        while (read(wakeup[0],&c,1)<0 && errno==EINTR) {}
        REAL(close)(wakeup[0]);
        errno = EBADF;
        return -1;
    }
    return REAL(accept)(fd,addr,size);
}
int close(int fd) {
    if (fd >= 0 && fd == listener) {
        listener = -1;
        REAL(close)(wakeup[1]);
    }
    return REAL(close)(fd);
}
