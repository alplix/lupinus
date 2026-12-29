#include <dispatch/dispatch.h>
#include <stdint.h>
#include "_cgo_export.h"

static void startTray(void *context) {
    lupinusStartTray((uintptr_t)context);
}

void lupinusScheduleTrayStart(uintptr_t handle) {
    dispatch_async_f(dispatch_get_main_queue(), (void *)handle, startTray);
}
