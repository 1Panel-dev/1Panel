//go:build !xpack && !enterprise

package server

import "time"

func InitOthersBeforeHook() {
}

func InitOthersAfterHook() {
}

func InitOthersAfterListen(time.Time) {
}
