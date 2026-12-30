// Test-only substitute for LibreOffice's single-instance listener when
// the build sandbox refuses bind(2). No network server is created.
#define _GNU_SOURCE
#include <errno.h>
#include <string.h>
#include <unistd.h>
#include <sys/socket.h>
#include <sys/un.h>
#include <sys/syscall.h>
#include <stdatomic.h>
#include <fcntl.h>

static atomic_int listener = -1, wakeup = -1;

int bind(int fd, const struct sockaddr *addr, socklen_t n) {
    int status = syscall(SYS_bind, fd, addr, n);
    if (status != -1 || (errno != EPERM && errno != EACCES) ||
        addr->sa_family != AF_UNIX || listener >= 0) return status;
    const struct sockaddr_un *u = (const void *)addr;
    if (!memmem(u->sun_path, n - sizeof(sa_family_t), "OSL_PIPE", 8)) return status;
    int p[2];
    if (pipe2(p, O_CLOEXEC)) return -1;
    if (dup2(p[0], fd) < 0) {
        close(p[0]); close(p[1]); return -1;
    }
    close(p[0]);
    listener = fd;
    wakeup = p[1];
    return 0;
}
int listen(int fd, int backlog) {
    return fd == listener ? 0 : syscall(SYS_listen, fd, backlog);
}
static void wake(void) {
    int w = atomic_exchange(&wakeup, -1);
    if (w >= 0) syscall(SYS_close, w);
}
int shutdown(int fd, int how) {
    if (fd == listener) { wake(); return 0; }
    return syscall(SYS_shutdown, fd, how);
}
int close(int fd) {
    if (fd == listener && fd >= 0) { wake(); listener = -1; }
    return syscall(SYS_close, fd);
}
int accept(int fd, struct sockaddr *addr, socklen_t *len) {
    if (fd != listener) return syscall(SYS_accept, fd, addr, len);
    char c;
    while (read(fd, &c, 1) == -1 && errno == EINTR) {}
    errno = EBADF;
    return -1;
}
