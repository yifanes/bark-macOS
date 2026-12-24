//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c -mmacosx-version-min=14.0
#cgo LDFLAGS: -framework Cocoa -framework UserNotifications -framework ServiceManagement

#import <Cocoa/Cocoa.h>
#import <UserNotifications/UserNotifications.h>
#import <ServiceManagement/ServiceManagement.h>
#import <objc/runtime.h>

static NSLock *barkLock;
static BOOL barkAuthResult;
static BOOL barkAuthDone;
static int barkAuthStatus; // 0 unknown 1 granted 2 denied 3 notDetermined
static NSString *barkSettingsJSON;
static NSString *barkDeliverError;

static NSString *barkEscaped(NSString *s) { return s ? s : @""; }

// MARK: - auth / settings

static void barkAuthCompletion(BOOL granted, NSError *err) {
  @synchronized(barkLock) {
    barkAuthResult = granted;
    barkAuthDone = YES;
    barkAuthStatus = granted ? 1 : 2;
  }
}

// Run block on the main thread (UNUserNotificationCenter delivers its
// completion handlers on the main queue; spinning a worker thread's run
// loop never fires them). Safe to call from any thread.
// Run block on the main thread. Uses an async hop + semaphore so that
// callers on a worker thread never block forever when no run loop is
// pumping the main queue (headless mode): times out after 6s instead.
static void barkOnMain(void (^block)(void)) {
  if ([NSThread isMainThread]) { block(); return; }
  dispatch_semaphore_t sem = dispatch_semaphore_create(0);
  __block BOOL done = NO;
  dispatch_async(dispatch_get_main_queue(), ^{
    block();
    done = YES;
    dispatch_semaphore_signal(sem);
  });
  dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, (int64_t)6 * NSEC_PER_SEC));
  (void)done;
}

static BOOL barkRequestAuth(void) {
  barkLock = [[NSLock alloc] init];
  __block BOOL result = NO;
  barkOnMain(^{
    @synchronized(barkLock) { barkAuthDone = NO; }
    UNUserNotificationCenter *c = [UNUserNotificationCenter currentNotificationCenter];
    [c requestAuthorizationWithOptions:(UNAuthorizationOptionAlert | UNAuthorizationOptionBadge | UNAuthorizationOptionSound)
                     completionHandler:^(BOOL granted, NSError *err) {
      barkAuthCompletion(granted, err);
    }];
    // Pump the main run loop (we are on the main thread here) until the
    // user decides or 30s elapse.
    NSDate *deadline = [NSDate dateWithTimeIntervalSinceNow:30];
    while ([[NSDate date] timeIntervalSinceDate:deadline] < 0) {
      @synchronized(barkLock) { if (barkAuthDone) break; }
      CFRunLoopRunInMode(kCFRunLoopDefaultMode, 0.05, true);
    }
    @synchronized(barkLock) {
      result = barkAuthDone ? barkAuthResult : NO;
      if (!barkAuthDone) barkAuthStatus = 0;
    }
  });
  return result;
}

static int barkAuthStatusCode(void) { return barkAuthStatus; }

static void barkSettingsCompletion(UNNotificationSettings *settings) {
  NSDictionary *d = @{
    @"auth": @(settings.authorizationStatus),
    @"alert": @(settings.alertSetting),
    @"sound": @(settings.soundSetting),
    @"center": @(settings.notificationCenterSetting),
    @"lock": @(settings.lockScreenSetting),
  };
  NSError *e = nil;
  NSData *data = [NSJSONSerialization dataWithJSONObject:d options:0 error:&e];
  barkSettingsJSON = data ? [[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding] : @"{}";
}

// Returns a malloc'd UTF-8 string (caller frees) — never an NSString*, which
// cgo would misread as raw object memory.
static const char *barkGetSettingsJSON(void) {
  barkSettingsJSON = nil;
  barkOnMain(^{
    [[UNUserNotificationCenter currentNotificationCenter] getNotificationSettingsWithCompletionHandler:^(UNNotificationSettings *settings) {
      barkSettingsCompletion(settings);
    }];
    NSDate *deadline = [NSDate dateWithTimeIntervalSinceNow:5];
    while (!barkSettingsJSON && [[NSDate date] timeIntervalSinceDate:deadline] < 0) {
      CFRunLoopRunInMode(kCFRunLoopDefaultMode, 0.05, true);
    }
  });
  NSString *s = barkSettingsJSON ?: @"{}";
  return strdup([s UTF8String]);
}

// MARK: - notification delivery

static void barkDeliverCompletion(NSError *err) { (void)err; }

static void barkDeliver(const char *jsonStr) {
  NSData *data = [NSData dataWithBytes:jsonStr length:strlen(jsonStr)];
  NSDictionary *j = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
  if (![j isKindOfClass:[NSDictionary class]]) return;
  NSString *title = barkEscaped(j[@"title"]);
  if (title.length == 0) title = @"Bark";
  UNMutableNotificationContent *content = [[UNMutableNotificationContent alloc] init];
  content.title = title;
  content.subtitle = barkEscaped(j[@"subtitle"]);
  content.body = barkEscaped(j[@"body"]);
  content.categoryIdentifier = @"me.fin.bark.macos.notification";
  content.userInfo = [j[@"userInfo"] isKindOfClass:[NSDictionary class]] ? j[@"userInfo"] : @{};
  NSString *level = barkEscaped(j[@"level"]);
  if ([level isEqualToString:@"passive"]) content.interruptionLevel = UNNotificationInterruptionLevelPassive;
  else if ([level isEqualToString:@"timeSensitive"]) content.interruptionLevel = UNNotificationInterruptionLevelTimeSensitive;
  else if ([level isEqualToString:@"critical"]) {
    content.interruptionLevel = UNNotificationInterruptionLevelCritical;
    if (j[@"sound"] && ![j[@"sound"] isEqualToString:@""]) {
      content.sound = [UNNotificationSound criticalSoundNamed:j[@"sound"] withAudioVolume:([j[@"volume"] floatValue] > 0 ? [j[@"volume"] floatValue] : 0.5f)];
    } else {
      content.sound = [UNNotificationSound defaultCriticalSoundWithAudioVolume:([j[@"volume"] floatValue] > 0 ? [j[@"volume"] floatValue] : 0.5f)];
    }
  } else {
    content.interruptionLevel = UNNotificationInterruptionLevelActive;
    if (j[@"sound"] && ![j[@"sound"] isEqualToString:@""]) {
      content.sound = [UNNotificationSound soundNamed:j[@"sound"]];
    } else {
      content.sound = UNNotificationSound.defaultSound;
    }
  }
  if ([j[@"attachments"] isKindOfClass:[NSArray class]]) {
    NSMutableArray *atts = [NSMutableArray array];
    for (NSDictionary *a in j[@"attachments"]) {
      NSError *ae = nil;
      UNNotificationAttachment *att = [UNNotificationAttachment attachmentWithIdentifier:a[@"identifier"] URL:[NSURL fileURLWithPath:a[@"path"]] options:nil error:&ae];
      if (att) [atts addObject:att];
    }
    content.attachments = atts;
  }
  UNNotificationRequest *req = [UNNotificationRequest requestWithIdentifier:j[@"identifier"] content:content trigger:[UNTimeIntervalNotificationTrigger triggerWithTimeInterval:0.2 repeats:NO]];
  [[UNUserNotificationCenter currentNotificationCenter] addNotificationRequest:req withCompletionHandler:^(NSError *err) { barkDeliverCompletion(err); }];
}

// MARK: - removal / categories

static void barkRemove(const char *jsonStr) {
  NSData *data = [NSData dataWithBytes:jsonStr length:strlen(jsonStr)];
  NSArray *ids = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
  if (![ids isKindOfClass:[NSArray class]]) return;
  UNUserNotificationCenter *c = [UNUserNotificationCenter currentNotificationCenter];
  [c removeDeliveredNotificationsWithIdentifiers:ids];
  [c removePendingNotificationRequestsWithIdentifiers:ids];
}

static void barkRegisterCategories(void) {
  UNNotificationAction *copy = [UNNotificationAction actionWithIdentifier:@"copy" title:@"复制" options:0];
  UNNotificationAction *open = [UNNotificationAction actionWithIdentifier:@"open" title:@"打开" options:UNNotificationActionOptionForeground];
  UNNotificationCategory *cat = [UNNotificationCategory categoryWithIdentifier:@"me.fin.bark.macos.notification" actions:@[copy, open] intentIdentifiers:@[] options:0];
  [[UNUserNotificationCenter currentNotificationCenter] setNotificationCategories:[NSSet setWithObject:cat]];
}

// MARK: - delegate (copy/open actions, foreground presentation)

static NSString *barkPendingAction = nil;
static NSString *barkPendingUserInfo = nil;
static BOOL barkPendingShowWindow = NO;
static const char *barkDrainResponse(void) {
  // Called from Go: returns "action\nuserInfoJSON" and clears the pending slot.
  if (!barkPendingAction) return NULL;
  NSString *payload = [barkPendingAction stringByAppendingFormat:@"\n%@", barkPendingUserInfo ?: @"{}"];
  barkPendingAction = nil; barkPendingUserInfo = nil;
  return strdup([payload UTF8String]);
}
static int barkShouldShowWindow(const char *action, const char *userInfoJSON) {
  barkPendingAction = [NSString stringWithUTF8String:action];
  barkPendingUserInfo = [NSString stringWithUTF8String:userInfoJSON];
  return 0; // handled asynchronously by Go
}

@interface BarkDelegate : NSObject <UNUserNotificationCenterDelegate>
@end
@implementation BarkDelegate
- (void)userNotificationCenter:(UNUserNotificationCenter *)center
       willPresentNotification:(UNNotification *)notification
         withCompletionHandler:(void (^)(UNNotificationPresentationOptions))completionHandler {
  NSDictionary *ui = notification.request.content.userInfo;
  NSString *level = ui[@"bark.level"];
  if ([level isEqualToString:@"passive"]) {
    completionHandler(UNNotificationPresentationOptionList);
    return;
  }
  completionHandler(UNNotificationPresentationOptionBanner | UNNotificationPresentationOptionList | UNNotificationPresentationOptionSound);
}
- (void)userNotificationCenter:(UNUserNotificationCenter *)center
    didReceiveNotificationResponse:(UNNotificationResponse *)response
         withCompletionHandler:(void (^)(void))completionHandler {
  NSString *uiStr = @"{}";
  @try {
    NSError *e = nil;
    NSData *d = [NSJSONSerialization dataWithJSONObject:response.notification.request.content.userInfo options:0 error:&e];
    if (d) uiStr = [[NSString alloc] initWithData:d encoding:NSUTF8StringEncoding];
  } @catch (NSException *ex) {}
  barkShouldShowWindow(response.actionIdentifier.UTF8String, uiStr.UTF8String);
  completionHandler();
}
@end

static void barkInstallDelegate(void) {
  [[UNUserNotificationCenter currentNotificationCenter] setDelegate:[[BarkDelegate alloc] init]];
}

// MARK: - sounds (NSSound)

static NSSound *barkLoadSound(NSString *name) {
  NSString *path = [NSHomeDirectory() stringByAppendingPathComponent:[NSString stringWithFormat:@"Library/Sounds/%@", name]];
  NSSound *s = [[NSSound alloc] initWithContentsOfFile:path byReference:YES];
  if (s) return s;
  NSString *alt = [NSHomeDirectory() stringByAppendingPathComponent:[NSString stringWithFormat:@"Library/Sounds/%@", [name stringByDeletingPathExtension]]];
  return [[NSSound alloc] initWithContentsOfFile:alt byReference:YES];
}
static void barkPlayOnce(const char *name, float volume) {
  NSSound *s = barkLoadSound([NSString stringWithUTF8String:name]);
  if (!s) return;
  s.volume = volume;
  [s play];
}
static void barkStopAll(void) {
  // NSSound has no public cache enumeration; call-playback state is owned by Go-side call loop.
}

// MARK: - launch at login

static int barkLaunchStatus(void) {
  SMAppService *svc = [SMAppService mainAppService];
  switch (svc.status) {
    case SMAppServiceStatusEnabled: return 1;
    case SMAppServiceStatusRequiresApproval: return 2;
    case SMAppServiceStatusNotRegistered: return 3;
    default: return 4;
  }
}
static BOOL barkRegisterLaunch(void) {
  NSError *e = nil;
  return [[SMAppService mainAppService] registerAndReturnError:&e];
}
static BOOL barkUnregisterLaunch(void) {
  NSError *e = nil;
  return [[SMAppService mainAppService] unregisterAndReturnError:&e];
}
static void barkOpenLoginItems(void) {
  [SMAppService openSystemSettingsLoginItems];
}
static void barkOpenNotificationSettings(void) {
  [[NSWorkspace sharedWorkspace] openURL:[NSURL URLWithString:@"x-apple.systempreferences:com.apple.preference.notifications"]];
}
static void barkOpenURL(const char *urlStr) {
  NSURL *u = [NSURL URLWithString:[NSString stringWithUTF8String:urlStr]];
  if (u) [[NSWorkspace sharedWorkspace] openURL:u];
}
static void barkActivate(void) {
  [NSApp activateIgnoringOtherApps:YES];
}
static BOOL barkAcceptsFirstMouse(id self, SEL _cmd, NSEvent *event) { (void)self; (void)_cmd; (void)event; return YES; }
static void barkEnableClickThrough(void) {
  Class cls = objc_getClass("WKWebView");
  if (!cls) return;
  Method m = class_getInstanceMethod(cls, @selector(acceptsFirstMouse:));
  if (!m) return;
  method_setImplementation(m, (IMP)barkAcceptsFirstMouse);
}
static BOOL barkSetClipboard(const char *text) {
  __block BOOL ok = NO;
  barkOnMain(^{
    NSPasteboard *pb = [NSPasteboard generalPasteboard];
    [pb clearContents];
    ok = [pb setString:[NSString stringWithUTF8String:text] forType:NSPasteboardTypeString];
  });
  if (ok) return YES;
  // Fallback for environments without a pumping main run loop (headless):
  // NSPasteboard general access is safe enough for a single string write.
  NSPasteboard *pb = [NSPasteboard generalPasteboard];
  [pb clearContents];
  return [pb setString:[NSString stringWithUTF8String:text] forType:NSPasteboardTypeString];
}

*/
import "C"

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"unsafe"
)

var (
	nativeAuthMu sync.Mutex
	nativeAuth   bool
	nativeAuthOK bool
)

func nativeRequestAuth() bool {
	nativeAuthMu.Lock()
	defer nativeAuthMu.Unlock()
	if nativeAuthOK {
		return nativeAuth
	}
	ok := bool(C.barkRequestAuth())
	nativeAuth, nativeAuthOK = ok, true
	return ok
}

func nativeNotificationSettings() map[string]any {
	cs := C.barkGetSettingsJSON()
	defer C.free(unsafe.Pointer(cs))
	var out map[string]any
	_ = json.Unmarshal([]byte(C.GoString(cs)), &out)
	if out == nil {
		out = map[string]any{}
	}
	return out
}

func nativeDeliver(payload map[string]any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	C.barkDeliver((*C.char)(unsafe.Pointer(&b[0])))
	return nil
}

func nativeRemoveDelivered(ids []string) {
	b, _ := json.Marshal(ids)
	C.barkRemove((*C.char)(unsafe.Pointer(&b[0])))
}

func nativeRegisterCategories() { C.barkRegisterCategories() }
func nativeInstallDelegate()    { C.barkInstallDelegate() }

func nativeDrainResponse() (string, string, bool) {
	cs := C.barkDrainResponse()
	if cs == nil {
		return "", "", false
	}
	payload := C.GoString(cs)
	// Free the strdup'd string.
	C.free(unsafe.Pointer(cs))
	parts := strings.SplitN(payload, "\n", 2)
	if len(parts) != 2 {
		return "", "", false
	}
	return parts[0], parts[1], true
}

func nativePlayOnce(name string, volume float32) {
	C.barkPlayOnce(C.CString(name), C.float(volume))
}

func nativeStopAllSounds() { C.barkStopAll() }

func nativeLaunchStatus() int { return int(C.barkLaunchStatus()) }

func nativeRegisterLaunch() bool { return bool(C.barkRegisterLaunch()) }

func nativeUnregisterLaunch() bool { return bool(C.barkUnregisterLaunch()) }

func nativeOpenLoginItems()           { C.barkOpenLoginItems() }
func nativeOpenNotificationSettings() { C.barkOpenNotificationSettings() }
func nativeOpenURL(u string)          { C.barkOpenURL(C.CString(u)) }
func nativeActivate()                 { C.barkActivate() }
func nativeEnableClickThrough()       { C.barkEnableClickThrough() }

// copyToClipboard writes via NSPasteboard on the main thread. A pbcopy
// child process does not reliably update the user's pasteboard in this
// app's session, so do not shell out.
func copyToClipboard(text string) error {
	cs := C.CString(text)
	defer C.free(unsafe.Pointer(cs))
	if !C.barkSetClipboard(cs) {
		return fmt.Errorf("NSPasteboard 写入失败")
	}
	return nil
}

// installBundledSounds copies embedded .caf files to ~/Library/Sounds,
// converting via afconvert to the notification-compatible format first.
func installBundledSounds() {
	dir := filepath.Join(os.Getenv("HOME"), "Library", "Sounds")
	_ = os.MkdirAll(dir, 0o755)
	for _, name := range []string{"alarm", "anticipate", "bell", "birdsong", "bloom", "calypso", "chime", "choo", "descent", "electronic", "fanfare", "glass", "gotosleep", "healthnotification", "horn", "ladder", "mailsent", "minuet", "multiwayinvitation", "newmail", "newsflash", "noir", "paymentsuccess", "shake", "sherwoodforest", "silence", "spell", "suspense", "telegraph", "tiptoes", "typewriters", "update"} {
		data, err := soundsFS.ReadFile("sounds/" + name + ".caf")
		if err != nil {
			continue
		}
		dest := filepath.Join(dir, name+".caf")
		if _, err := os.Stat(dest); err == nil {
			continue
		}
		tmp := filepath.Join(dir, "."+name+".tmp.caf")
		if err := os.WriteFile(tmp, data, 0o644); err != nil {
			continue
		}
		if err := exec.Command("afconvert", tmp, dest, "-f", "caff", "-d", "ima4").Run(); err != nil {
			_ = os.Remove(tmp)
			_ = os.Rename(tmp, dest)
		} else {
			_ = os.Remove(tmp)
		}
	}
}
