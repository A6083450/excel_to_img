#import <AppKit/AppKit.h>
#include <stdint.h>

extern int excelImagePreviewPinch(uintptr_t handle, double x, double y, double magnification);

void *excel_image_monitor_pinch(uintptr_t handle) {
    @autoreleasepool {
        id monitor = [NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskMagnify
            handler:^NSEvent *(NSEvent *event) {
                NSWindow *window = event.window;
                if (!window || window != NSApp.mainWindow || window.attachedSheet || NSApp.modalWindow) {
                    return event;
                }
                NSView *view = window.contentView;
                if (!view) {
                    return event;
                }
                NSPoint point = [view convertPoint:event.locationInWindow fromView:nil];
                NSRect bounds = view.bounds;
                CGFloat y = view.isFlipped ? point.y - NSMinY(bounds) : NSMaxY(bounds) - point.y;
                return excelImagePreviewPinch(handle, point.x - NSMinX(bounds), y, event.magnification) ? nil : event;
            }];
        return [monitor retain];
    }
}

void excel_image_stop_pinch(void *pointer) {
    @autoreleasepool {
        id monitor = (id)pointer;
        if (monitor) {
            [NSEvent removeMonitor:monitor];
            [monitor release];
        }
    }
}
