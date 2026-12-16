//go:build android

package main

/*
#include <jni.h>
*/
import "C"
import "sync"

var startOnce sync.Once

//export Java_com_wails_app_MainActivity_nativeStartGoMain
func Java_com_wails_app_MainActivity_nativeStartGoMain(env *C.JNIEnv, thiz C.jobject) {
	startOnce.Do(func() {
		go main()
	})
}
