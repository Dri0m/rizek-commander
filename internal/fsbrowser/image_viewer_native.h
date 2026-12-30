#ifndef RIZEK_IMAGE_VIEWER_NATIVE_H
#define RIZEK_IMAGE_VIEWER_NATIVE_H
#include <stdint.h>
typedef struct rizek_image rizek_image;
rizek_image *rizek_image_init(const char *library, char *error, int capacity);
int rizek_image_load(rizek_image *image, const char *path, const char *loader, char *error, int capacity);
int rizek_image_width(rizek_image *image);
int rizek_image_height(rizek_image *image);
int rizek_image_pages(rizek_image *image);
int rizek_image_pixel_bytes(rizek_image *image);
int rizek_image_prepare(rizek_image *image);
int rizek_image_alpha(rizek_image *image);
int rizek_image_preview(rizek_image *image, const char *path, int shrink);
int rizek_image_tiles(rizek_image *image, const char *path);
const char *rizek_image_error(rizek_image *image);
void rizek_image_close(rizek_image *image);
uint64_t rizek_image_process_memory(int pid);
#endif
