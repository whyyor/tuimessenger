// gomuks - A terminal Matrix client written in Go.
// Copyright (C) 2020 Tulir Asokan
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package notification

import (
	"runtime"
	"sync"

	"git.sr.ht/~jackmordaunt/go-toast/v2/wintoast"
)

// SendFrom ignores the source network; only macOS attributes notifications.
func SendFrom(_, title, text string, critical, sound bool) error {
	return Send(title, text, critical, sound)
}

// Send shows a toast through the Windows Runtime directly. Never through a PowerShell script: title and text come
// from other people, and a script would run any $(...) in them.
func Send(title, text string, critical, sound bool) error {
	return pushToast(appID, toastXML(title, text, critical, sound))
}

// toastRequest is a notification for toastWorker to show; the result goes to done.
type toastRequest struct {
	appID, doc string
	done       chan error
}

// toastRequests starts toastWorker on first use.
var toastRequests = sync.OnceValue(func() chan<- toastRequest {
	requests := make(chan toastRequest)
	go toastWorker(requests)
	return requests
})

// toastWorker shows every notification from one thread that never ends. wintoast sets up the Windows Runtime once, on
// the first thread that uses it, and Windows takes that down again when the thread ends: a notification sent then
// could crash the app.
func toastWorker(requests <-chan toastRequest) {
	runtime.LockOSThread()
	for req := range requests {
		req.done <- showToast(req.appID, req.doc)
	}
}

func pushToast(appID, doc string) error {
	done := make(chan error, 1)
	toastRequests() <- toastRequest{appID, doc, done}
	return <-done
}

// showToast is swapped in tests. No PowerShell fallback, see Send.
var showToast = func(appID, doc string) error {
	return wintoast.Push(appID, doc)
}

// SendTagged ignores the tag: only macOS can remove notifications later.
func SendTagged(source, _, title, text string, critical, sound bool) error {
	return SendFrom(source, title, text, critical, sound)
}

// Remove is a no-op outside macOS.
func Remove(_, _ string) error {
	return nil
}
