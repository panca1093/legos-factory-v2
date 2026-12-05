//go:build darwin && cgo && embedstatic

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#include <stdlib.h>
int legosRestrictNavigation(void *window, const char *launchURL);
*/
import "C"

import (
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func restrictNavigation(window unsafe.Pointer, launchURL string) bool {
	raw := C.CString(launchURL)
	defer C.free(unsafe.Pointer(raw))
	var installed bool
	application.InvokeSync(func() {
		installed = C.legosRestrictNavigation(window, raw) == 1
	})
	return installed
}
