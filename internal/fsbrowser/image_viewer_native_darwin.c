// The stable libvips C ABI is loaded only inside the disposable decoder
// process. Rizek builds and starts without libvips headers or libraries.
#include "image_viewer_native.h"
#include <dlfcn.h>
#include <libproc.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/resource.h>

struct rizek_image {
    void *library, *source, *display;
    int (*init)(const char *);
    int (*version)(int);
    void (*shutdown)(void);
    int (*call)(const char *, ...);
    void (*unref)(void *);
    int (*width)(const void *);
    int (*height)(const void *);
    int (*bands)(const void *);
    int (*format)(const void *);
    unsigned long (*typeof_field)(const void *, const char *);
    int (*get_int)(const void *, const char *, int *);
    const char *(*error)(void);
    void (*cache_max)(int);
    void (*cache_mem)(size_t);
    void (*concurrency)(int);
};

#define LOAD(member, name) do { \
    *(void **)(&image->member) = dlsym(image->library, name); \
    if (!image->member) { snprintf(error, capacity, "Installed libvips is missing %s. Run brew upgrade vips.", name); goto fail; } \
} while (0)

rizek_image *rizek_image_init(const char *library, char *error, int capacity) {
    rizek_image *image = calloc(1, sizeof(*image));
    if (!image) return NULL;
    image->library = dlopen(library, RTLD_NOW | RTLD_LOCAL);
    if (!image->library) { snprintf(error, capacity, "Could not load libvips. Run brew reinstall vips."); goto fail; }
    LOAD(init, "vips_init"); LOAD(version, "vips_version");
    LOAD(shutdown, "vips_shutdown"); LOAD(call, "vips_call");
    LOAD(unref, "g_object_unref"); LOAD(width, "vips_image_get_width");
    LOAD(height, "vips_image_get_height"); LOAD(bands, "vips_image_get_bands");
    LOAD(format, "vips_image_get_format");
    LOAD(typeof_field, "vips_image_get_typeof"); LOAD(get_int, "vips_image_get_int");
    LOAD(error, "vips_error_buffer"); LOAD(cache_max, "vips_cache_set_max");
    LOAD(cache_mem, "vips_cache_set_max_mem"); LOAD(concurrency, "vips_concurrency_set");
    if (image->version(0) != 8 || image->version(1) < 18) {
        snprintf(error, capacity, "Image viewer requires libvips 8.18 or newer in the 8.x series. Run brew upgrade vips."); goto fail;
    }
    if (image->init("rizek-image-decoder")) { snprintf(error, capacity, "Could not initialize libvips."); goto fail; }
    image->cache_max(0); image->cache_mem(128 * 1024 * 1024); image->concurrency(2);
    return image;
fail:
    if (image->library) dlclose(image->library);
    free(image);
    return NULL;
}

int rizek_image_load(rizek_image *image, const char *path, const char *loader, char *error, int capacity) {
    // Only the Go helper's explicit loader allowlist reaches this call.
    // VIPS_ACCESS_RANDOM=0; large sequential images spill to private TMPDIR.
    int status = !strcmp(loader, "dcrawload")
        ? image->call(loader, path, &image->source, "access", 0, "bitdepth", 16, NULL)
        : image->call(loader, path, &image->source, "access", 0, "fail-on", 2, NULL);
    if (status) { snprintf(error, capacity, "%s", image->error()); return -1; }
    if (image->bands(image->source) < 1 || image->bands(image->source) > 5) {
        snprintf(error, capacity, "Unsupported number of image channels."); return -1;
    }
    return 0;
}

int rizek_image_width(rizek_image *image) { return image->width(image->display ? image->display : image->source); }
int rizek_image_height(rizek_image *image) { return image->height(image->display ? image->display : image->source); }
int rizek_image_pixel_bytes(rizek_image *image) {
    static const int sizes[] = {1, 1, 2, 2, 4, 4, 4, 8, 8, 16};
    int format = image->format(image->source);
    return image->bands(image->source) * (format >= 0 && format < 10 ? sizes[format] : 16);
}
int rizek_image_pages(rizek_image *image) {
    int pages = 1;
    if (image->typeof_field(image->source, "n-pages")) image->get_int(image->source, "n-pages", &pages);
    return pages;
}
int rizek_image_prepare(rizek_image *image) {
    void *color = NULL;
    // 22 is VIPS_INTERPRETATION_sRGB. ICC conversion retains alpha.
    int result = image->typeof_field(image->source, "icc-profile-data")
        ? image->call("icc_transform", image->source, &color, "srgb", "embedded", 1, "depth", 8, NULL)
        : image->call("colourspace", image->source, &color, 22, NULL);
    if (result) return result;
    result = image->call("autorot", color, &image->display, NULL);
    image->unref(color);
    return result;
}
int rizek_image_alpha(rizek_image *image) {
    int bands = image->bands(image->display ? image->display : image->source);
    return bands == 2 || bands == 4;
}
int rizek_image_preview(rizek_image *image, const char *path, int shrink) {
    void *preview = NULL;
    // The preview is pyramid level 1/shrink, so the viewer needs no tiles up
    // to that density. thumbnail_image premultiplies alpha while shrinking.
    int width = (image->width(image->display) + shrink - 1) / shrink;
    int height = (image->height(image->display) + shrink - 1) / shrink;
    if (image->call("thumbnail_image", image->display, &preview, width, "height", height, "size", 2, NULL)) return -1;
    // Opaque images use JPEG; PNG preserves alpha.
    int result = rizek_image_alpha(image)
        ? image->call("pngsave", preview, path, "compression", 1, "keep", 0, NULL)
        : image->call("jpegsave", preview, path, "Q", 90, "keep", 0, NULL);
    image->unref(preview);
    return result;
}
int rizek_image_tiles(rizek_image *image, const char *path) {
    return image->call("dzsave", image->display, path, "tile-size", 512, "overlap", 1,
        "suffix", rizek_image_alpha(image) ? ".png[compression=1,keep=none]" : ".jpg[Q=90,keep=none]", "depth", 0, NULL);
}
const char *rizek_image_error(rizek_image *image) { return image->error(); }
void rizek_image_close(rizek_image *image) {
    if (!image) return;
    if (image->display) image->unref(image->display);
    if (image->source) image->unref(image->source);
    image->shutdown();
    // The helper exits immediately. Do not unload modules under GLib globals.
    free(image);
}
uint64_t rizek_image_process_memory(int pid) {
    struct rusage_info_v2 usage;
    if (proc_pid_rusage(pid, RUSAGE_INFO_V2, (rusage_info_t *)&usage) != 0) return 0;
    return usage.ri_phys_footprint;
}
