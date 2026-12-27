package main

// #include <jni.h>
// #include <stdlib.h>
// // GoNativeActivity.scan of packaging/android/back.patch; false if the activity has none.
// static jboolean scan(uintptr_t e, uintptr_t activity, const char *hint) {
// 	JNIEnv *env = (JNIEnv *)e;
// 	jclass c = (*env)->GetObjectClass(env, (jobject)activity);
// 	jmethodID m = (*env)->GetStaticMethodID(env, c, "scan", "(Ljava/lang/String;)V");
// 	if (m) {
// 		jstring h = (*env)->NewStringUTF(env, hint);
// 		(*env)->CallStaticVoidMethod(env, c, m, h);
// 		(*env)->DeleteLocalRef(env, h);
// 	}
// 	jboolean bad = (*env)->ExceptionCheck(env);
// 	(*env)->ExceptionClear(env);
// 	(*env)->DeleteLocalRef(env, c);
// 	return !bad;
// }
// static const char *chars(JNIEnv *env, jstring s) { return (*env)->GetStringUTFChars(env, s, NULL); }
// static void release(JNIEnv *env, jstring s, const char *c) { (*env)->ReleaseStringUTFChars(env, s, c); }
import "C"

import (
	"sync/atomic"
	"unsafe"

	"fyne.io/fyne/v2/driver"

	"greedster/internal/ui"
)

type scanning struct {
	read   func(text string) bool
	failed func()
}

// scan is the last one asked for; Java's threads read it.
var scan atomic.Pointer[scanning]

func init() {
	ui.Scan = func(hint string, read func(string) bool, failed func()) {
		scan.Store(&scanning{read, failed})
		h := C.CString(hint)
		defer C.free(unsafe.Pointer(h))
		opened := false
		err := driver.RunNative(func(ctx any) error {
			a := ctx.(*driver.AndroidContext)
			opened = C.scan(C.uintptr_t(a.Env), C.uintptr_t(a.Ctx), h) != 0
			return nil
		})
		if err != nil || !opened {
			failed()
		}
	}
}

//export Java_org_golang_app_ScanActivity_scanned
func Java_org_golang_app_ScanActivity_scanned(env *C.JNIEnv, _ C.jclass, text C.jstring) C.jboolean {
	c := C.chars(env, text)
	defer C.release(env, text, c)
	if scan.Load().read(C.GoString(c)) {
		return 1
	}
	return 0
}

//export Java_org_golang_app_ScanActivity_failed
func Java_org_golang_app_ScanActivity_failed(*C.JNIEnv, C.jclass) { scan.Load().failed() }
