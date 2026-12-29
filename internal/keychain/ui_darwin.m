// Only the native interactions live here. Go owns storage and validation.
#import <AppKit/AppKit.h>
#import <LocalAuthentication/LocalAuthentication.h>

int approveSession(int64_t timeout, const char *reason) {
    @autoreleasepool {
        NSApplication *app = [NSApplication sharedApplication];
        [app setActivationPolicy:NSApplicationActivationPolicyAccessory];
        [app activateIgnoringOtherApps:YES];
        LAContext *context = [LAContext new];
        context.touchIDAuthenticationAllowableReuseDuration = 0;
        LAPolicy policy = LAPolicyDeviceOwnerAuthentication;
        if (![context canEvaluatePolicy:policy error:NULL]) return -1;

        // LocalAuthentication replies on a private queue. Deliver the result
        // to the main run loop instead of blocking AppKit on a semaphore.
        __block int result = 0;
        [context evaluatePolicy:policy
                localizedReason:@(reason)
                          reply:^(BOOL allowed, NSError *error) {
            dispatch_async(dispatch_get_main_queue(), ^{
                result = allowed ? 1 : (error.code == LAErrorUserCancel ? -2 : -3);
            });
        }];
        const double end = NSProcessInfo.processInfo.systemUptime + (double)timeout / NSEC_PER_SEC;
        while (result == 0) {
            double remaining = end - NSProcessInfo.processInfo.systemUptime;
            if (remaining <= 0) break;
            CFRunLoopRunInMode(kCFRunLoopDefaultMode, MIN(remaining, 0.1), true);
        }
        [context invalidate];
        return result;
    }
}

int readClient(const char *message, char **clientID, char **secret) {
    @autoreleasepool {
        NSApplication *app = [NSApplication sharedApplication];
        [app setActivationPolicy:NSApplicationActivationPolicyAccessory];
        NSMenu *bar = [NSMenu new];
        NSMenuItem *edit = [NSMenuItem new];
        [bar addItem:edit];
        NSMenu *menu = [[NSMenu alloc] initWithTitle:@"Edit"];
        edit.submenu = menu;
        app.mainMenu = bar;
        [menu addItemWithTitle:@"Paste" action:@selector(paste:) keyEquivalent:@"v"];
        [menu addItemWithTitle:@"Select All" action:@selector(selectAll:) keyEquivalent:@"a"];
        [app activateIgnoringOtherApps:YES];

        NSAlert *alert = [NSAlert new];
        alert.messageText = @"Shared Sheets Go • Google OAuth";
        alert.informativeText = @(message);
        NSView *box = [[NSView alloc] initWithFrame:NSMakeRect(0, 0, 410, 84)];
        NSTextField *field = [[NSTextField alloc] initWithFrame:NSMakeRect(0, 48, 410, 28)];
        field.placeholderString = @"Web application client ID";
        NSSecureTextField *password = [[NSSecureTextField alloc] initWithFrame:NSMakeRect(0, 10, 410, 28)];
        password.placeholderString = @"OAuth client secret";
        [box addSubview:field];
        [box addSubview:password];
        field.nextKeyView = password;
        alert.accessoryView = box;
        [alert addButtonWithTitle:@"Save in Keychain"];
        [alert addButtonWithTitle:@"Cancel"];
        alert.window.initialFirstResponder = field;
        if ([alert runModal] != NSAlertFirstButtonReturn) return 0;
        *clientID = strdup(field.stringValue.UTF8String);
        *secret = strdup(password.stringValue.UTF8String);
        if (!*clientID || !*secret) {
            free(*clientID);
            free(*secret);
            return 0;
        }
        return 1;
    }
}
