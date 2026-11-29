//go:build darwin

// The window's own notifications, posted as the app (notify_darwin.go).

#import <AppKit/AppKit.h>
#import <UserNotifications/UserNotifications.h>
#include <stdlib.h>

extern void iflowNoticeOpened(char *run);

@interface IFlowNotices : NSObject <UNUserNotificationCenterDelegate>
@end

@implementation IFlowNotices
- (void)userNotificationCenter:(UNUserNotificationCenter *)center
       willPresentNotification:(UNNotification *)notification
         withCompletionHandler:(void (^)(UNNotificationPresentationOptions))done {
	done(UNNotificationPresentationOptionBanner | UNNotificationPresentationOptionSound);
}
- (void)userNotificationCenter:(UNUserNotificationCenter *)center
didReceiveNotificationResponse:(UNNotificationResponse *)response
         withCompletionHandler:(void (^)(void))done {
	NSString *run = response.notification.request.content.userInfo[@"run"];
	if (run != nil) {
		iflowNoticeOpened((char *)[run UTF8String]);
	}
	[NSApp activateIgnoringOtherApps:YES];
	done();
}
@end

static IFlowNotices *notices;

// iflowInBundle says the program runs as an app: only an app's own
// notifications are its own to post.
int iflowInBundle(void) {
	return [[NSBundle mainBundle] bundleIdentifier] != nil;
}

void iflowNoticesStart(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		notices = [IFlowNotices new];
		UNUserNotificationCenter *c = [UNUserNotificationCenter currentNotificationCenter];
		c.delegate = notices;
		[c requestAuthorizationWithOptions:(UNAuthorizationOptionAlert | UNAuthorizationOptionSound)
		                 completionHandler:^(BOOL granted, NSError *err) {}];
	});
}

void iflowNotice(const char *title, const char *body, const char *run) {
	UNMutableNotificationContent *content = [UNMutableNotificationContent new];
	content.title = [NSString stringWithUTF8String:title];
	content.body = [NSString stringWithUTF8String:body];
	content.sound = [UNNotificationSound defaultSound];
	content.userInfo = @{@"run" : [NSString stringWithUTF8String:run]};
	UNNotificationRequest *req = [UNNotificationRequest requestWithIdentifier:[[NSUUID UUID] UUIDString]
	                                                                  content:content
	                                                                  trigger:nil];
	[[UNUserNotificationCenter currentNotificationCenter] addNotificationRequest:req withCompletionHandler:nil];
}
