//go:build darwin

package ui

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit
#include <stdlib.h>
void CCShowHistory(const char *json, const char *status, const char *serverURL);
void CCUpdateHistoryStatus(const char *status);
void CCHistoryCopyResult(const char *message);
void CCHistoryReload(const char *json);
*/
import "C"

import (
	"encoding/json"
	"unsafe"
)

var activeTray *Tray

func setActiveTray(tray *Tray) { activeTray = tray }

func (t *Tray) showHistory() {
	data, err := json.Marshal(t.items())
	if err != nil {
		return
	}
	server := ""
	if t.serverURL != nil {
		server = t.serverURL()
	}
	jsonData := C.CString(string(data))
	status := C.CString(t.currentStatus())
	serverStr := C.CString(server)
	defer C.free(unsafe.Pointer(jsonData))
	defer C.free(unsafe.Pointer(status))
	defer C.free(unsafe.Pointer(serverStr))
	C.CCShowHistory(jsonData, status, serverStr)
}

func updatePanelStatus(status string) {
	value := C.CString(status)
	defer C.free(unsafe.Pointer(value))
	C.CCUpdateHistoryStatus(value)
}

//export ccHistoryConnect
func ccHistoryConnect() {
	if activeTray != nil {
		go activeTray.connect()
	}
}

//export ccHistoryDisconnect
func ccHistoryDisconnect() {
	if activeTray != nil {
		go activeTray.disconnect()
	}
}

//export ccHistoryQuit
func ccHistoryQuit() {
	if activeTray != nil {
		go activeTray.quit()
	}
}

//export ccHistoryCopy
func ccHistoryCopy(value *C.char) {
	if activeTray == nil || activeTray.copyHistory == nil {
		return
	}
	id := C.GoString(value)
	go func() {
		message := ""
		if err := activeTray.copyHistory(id); err != nil {
			message = err.Error()
		}
		result := C.CString(message)
		defer C.free(unsafe.Pointer(result))
		C.CCHistoryCopyResult(result)
	}()
}

//export ccHistoryClear
func ccHistoryClear() {
	if activeTray == nil || activeTray.clearHistory == nil {
		return
	}
	go func() {
		_ = activeTray.clearHistory()
		data, err := json.Marshal(activeTray.items())
		if err != nil {
			data = []byte("[]")
		}
		jsonData := C.CString(string(data))
		defer C.free(unsafe.Pointer(jsonData))
		C.CCHistoryReload(jsonData)
	}()
}
