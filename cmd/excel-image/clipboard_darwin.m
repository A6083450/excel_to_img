#import <AppKit/AppKit.h>
#include <stdbool.h>

bool excel_image_copy_png(const void *bytes, size_t length) {
    @autoreleasepool {
        NSData *data = [NSData dataWithBytes:bytes length:length];
        NSPasteboardItem *item = [[NSPasteboardItem alloc] init];
        BOOL wrote = [item setData:data forType:NSPasteboardTypePNG];
        if (wrote) {
            NSPasteboard *board = [NSPasteboard generalPasteboard];
            [board clearContents];
            wrote = [board writeObjects:@[item]];
        }
        [item release];
        return wrote;
    }
}
