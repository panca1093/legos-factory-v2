//go:build darwin && cgo && embedstatic

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <objc/runtime.h>

@interface LegosNavigation : NSObject <WKNavigationDelegate>
@property(nonatomic, strong) id<WKNavigationDelegate> original;
@property(nonatomic, copy) NSString *host;
@property(nonatomic, strong) NSNumber *port;
@end

@implementation LegosNavigation
- (BOOL)respondsToSelector:(SEL)selector {
    return [super respondsToSelector:selector] || [self.original respondsToSelector:selector];
}

- (id)forwardingTargetForSelector:(SEL)selector {
    return [self.original respondsToSelector:selector] ? self.original : [super forwardingTargetForSelector:selector];
}

- (void)webView:(WKWebView *)view decidePolicyForNavigationAction:(WKNavigationAction *)action
    decisionHandler:(void (^)(WKNavigationActionPolicy))decide {
    NSURL *url = action.request.URL;
    BOOL local = [url.scheme isEqualToString:@"http"] && [url.host isEqualToString:self.host]
        && [url.port isEqualToNumber:self.port];
    if (local && action.targetFrame != nil) {
        decide(WKNavigationActionPolicyAllow);
        return;
    }
    decide(WKNavigationActionPolicyCancel);
    if (local && action.navigationType == WKNavigationTypeLinkActivated) {
        [view loadRequest:action.request];
    } else if (action.navigationType == WKNavigationTypeLinkActivated
        && ([url.scheme isEqualToString:@"https"] || [url.scheme isEqualToString:@"http"])) {
        [[NSWorkspace sharedWorkspace] openURL:url];
    }
}
@end

static WKWebView *findWebView(NSView *view) {
    if ([view isKindOfClass:[WKWebView class]]) {
        return (WKWebView *)view;
    }
    for (NSView *child in view.subviews) {
        WKWebView *found = findWebView(child);
        if (found != nil) {
            return found;
        }
    }
    return nil;
}

int legosRestrictNavigation(void *window, const char *launchURL) {
    NSWindow *native = (__bridge NSWindow *)window;
    WKWebView *view = findWebView(native.contentView);
    if (view == nil) {
        return 0;
    }
    NSURL *url = [NSURL URLWithString:[NSString stringWithUTF8String:launchURL]];
    LegosNavigation *policy = [LegosNavigation new];
    policy.original = view.navigationDelegate;
    policy.host = url.host;
    policy.port = url.port;
    static char policyKey;
    objc_setAssociatedObject(view, &policyKey, policy, OBJC_ASSOCIATION_RETAIN_NONATOMIC);
    view.navigationDelegate = policy;
    return 1;
}
