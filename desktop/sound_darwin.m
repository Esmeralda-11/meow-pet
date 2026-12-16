//go:build darwin

#import <Cocoa/Cocoa.h>
#include "darwin_internal.h"

static NSSound *gCachedChimeSound = nil;
static NSUInteger gCachedChimeLen = 0;

void meowDarwinPlayChime(const void *wavBytes, int wavLen) {
    if (!wavBytes || wavLen <= 44) return;
    NSData *wavData = [NSData dataWithBytes:wavBytes length:(NSUInteger)wavLen];
    dispatch_async(dispatch_get_main_queue(), ^{
        if (!gCachedChimeSound || gCachedChimeLen != wavData.length) {
            gCachedChimeSound = [[NSSound alloc] initWithData:wavData];
            gCachedChimeLen = wavData.length;
        }
        if (!gCachedChimeSound) return;
        if ([gCachedChimeSound isPlaying]) {
            [gCachedChimeSound stop];
        }
        [gCachedChimeSound setCurrentTime:0.0];
        [gCachedChimeSound play];
    });
}
