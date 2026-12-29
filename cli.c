#define _POSIX_C_SOURCE 200809L
#include "html2xls_core.h"
#include <errno.h>
#include <inttypes.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>
#include <sys/stat.h>
#include <unistd.h>

static bool write_bytes(void *context, const void *data, size_t n) {
    return fwrite(data,1,n,context) == n;
}

static char *with_suffix(const char *name, const char *split, const char *suffix) {
    size_t prefix = (size_t)(split-name);
    char *s = malloc(prefix+strlen(suffix)+1);
    if (s) {
        memcpy(s,name,prefix);
        strcpy(s+prefix,suffix);
    }
    return s;
}

static const char *basename_of(const char *path) {
    const char *slash = strrchr(path,'/');
    return slash ? slash+1 : path;
}

static const char *check_output(const char *path, const struct stat *source, bool force) {
    struct stat st;
    if (!stat(path,&st)) {
        if (source->st_dev == st.st_dev && source->st_ino == st.st_ino)
            return "输入和输出是同一个文件";
        if (!S_ISREG(st.st_mode)) return "输出路径不是普通文件";
    } else if (errno != ENOENT) return "无法访问输出路径";
    if (!force && !lstat(path,&st)) return "输出文件已存在，请使用 --force 确认覆盖";
    return NULL;
}

static const char *convert_file(const char *input, const char *output, bool force,
                                HtxResult *result) {
    struct stat st;
    FILE *in = fopen(input,"rb");
    if (!in) return "无法打开输入文件";
    const char *error = NULL;
    char *data = NULL, *temp = NULL;
    if (fstat(fileno(in),&st) || !S_ISREG(st.st_mode) || st.st_size<0 ||
        (uintmax_t)st.st_size > PTRDIFF_MAX) {
        error = "无法读取输入文件大小或输入不是普通文件";
        goto done;
    }
    error = check_output(output,&st,force);
    if (error) goto done;
    size_t n = (size_t)st.st_size;
    data = malloc(n ? n : 1);
    temp = with_suffix(output,basename_of(output),".html2xls-XXXXXX");
    if (!data || !temp) { error = "内存不足"; goto done; }
    if (fread(data,1,n,in) != n || fgetc(in) != EOF || ferror(in)) {
        error = "输入文件读取失败或已改变";
        goto done;
    }
    int fd = mkstemp(temp);
    if (fd < 0) { error = "无法在输出目录创建临时文件"; goto done; }
    FILE *out = fdopen(fd,"wb");
    if (!out) {
        close(fd);
        error = "无法写入临时文件";
    } else {
        if (!htx_convert(data,n,write_bytes,out,result)) error = result->error;
        if (!error && (fflush(out) || fsync(fd))) error = "写入磁盘失败";
        if (fclose(out) && !error) error = "关闭临时文件失败";
    }
    /* link publishes atomically only when the destination does not exist. */
    if (!error) error = check_output(output,&st,force);
    if (!error && (force ? rename(temp,output) : link(temp,output)))
        error = "发布文件失败，请检查输出路径、权限或是否已有同名文件";
    if (error || !force) {
        if (unlink(temp)) error = "清理临时文件失败，请检查输出目录权限";
    }
done:
    fclose(in);
    free(data);
    free(temp);
    return error;
}

int main(int argc, char **argv) {
    /* A file-size quota must take the normal write-error cleanup path. */
    signal(SIGXFSZ,SIG_IGN);
    bool force = argc == 4 && !strcmp(argv[3],"--force");
    if (argc != 2 && argc != 3 && !force) goto usage;
    const char *input = argv[1], *output = argc>=3 ? argv[2] : NULL;
    if (!*input || *input=='-') goto usage;
    if (output) {
        const char *base = basename_of(output);
        size_t len = strlen(base);
        if (*output=='-' || len<=4 || strcasecmp(base+len-4,".xls")) goto usage;
    }
    char *generated = NULL;
    if (!output) {
        const char *base = basename_of(input), *dot = strrchr(base,'.');
        if (!dot || dot == base) dot = base+strlen(base);
        output = generated = with_suffix(input,dot,".xls");
        if (!output) { fprintf(stderr,"内存不足\n"); return 1; }
    }
    HtxResult result;
    const char *error = convert_file(input,output,force,&result);
    free(generated);
    if (error) {
        fprintf(stderr,"转换失败：%s\n",error);
        return 1;
    }
    printf("转换成功，%u 张表，%" PRIu64 " 行，%u 张图片已嵌入（%u 份媒体），"
           "%u 张图片未嵌入（损坏 %u，不支持 %u，外部 %u，超限 %u）\n",
           result.sheets,result.rows,result.embedded,result.unique_media,result.not_embedded,
           result.image_bad,result.image_unsupported,result.image_external,result.image_over_limit);
    return 0;
usage:
    fprintf(stderr,"用法：html2xls_cli 输入.html [输出.xls [--force]]\n");
    return 2;
}
