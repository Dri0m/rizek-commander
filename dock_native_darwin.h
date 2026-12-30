#include <stddef.h>
void rizekDockInstall(const void *bytes, size_t length);
void rizekDockUpdate(const char *json);
void rizekDockUninstall(void);
int rizekDockRenderFixture(const void *bytes, size_t length, const char *json, const char *path);
