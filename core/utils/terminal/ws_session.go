package terminal

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"sync"
	"time"

	"github.com/1Panel-dev/1Panel/core/global"
	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"
)

type safeBuffer struct {
	buffer bytes.Buffer
	mu     sync.Mutex
}

func (w *safeBuffer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buffer.Write(p)
}

// Drain returns an independent snapshot and leaves subsequent writes for the next drain.
func (w *safeBuffer) Drain() []byte {
	w.mu.Lock()
	defer w.mu.Unlock()
	data := bytes.Clone(w.buffer.Bytes())
	w.buffer.Reset()
	return data
}

const (
	WsMsgCmd       = "cmd"
	WsMsgResize    = "resize"
	WsMsgHeartbeat = "heartbeat"
)

type WsMsg struct {
	Type      string `json:"type"`
	Data      string `json:"data,omitempty"`      // WsMsgCmd
	Cols      int    `json:"cols,omitempty"`      // WsMsgResize
	Rows      int    `json:"rows,omitempty"`      // WsMsgResize
	Timestamp int    `json:"timestamp,omitempty"` // WsMsgHeartbeat
}

type LogicSshWsSession struct {
	stdinPipe   io.WriteCloser
	comboOutput *safeBuffer
	session     *ssh.Session
	wsConn      *websocket.Conn
	wsMu        sync.Mutex
	done        chan struct{}
	sshDone     chan struct{}
	closeOnce   sync.Once
	isAdmin     bool
	IsFlagged   bool
}

func NewLogicSshWsSession(cols, rows int, sshClient *ssh.Client, wsConn *websocket.Conn, initCmd string) (*LogicSshWsSession, error) {
	sshSession, err := sshClient.NewSession()
	if err != nil {
		return nil, err
	}
	started := false
	defer func() {
		if !started {
			_ = sshSession.Close()
		}
	}()

	stdinP, err := sshSession.StdinPipe()
	if err != nil {
		return nil, err
	}

	comboWriter := new(safeBuffer)
	sshSession.Stdout = comboWriter
	sshSession.Stderr = comboWriter

	modes := ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}
	if err := sshSession.RequestPty("xterm", rows, cols, modes); err != nil {
		return nil, err
	}
	if err := sshSession.Shell(); err != nil {
		return nil, err
	}
	started = true
	if len(initCmd) != 0 {
		time.Sleep(100 * time.Millisecond)
		_, _ = stdinP.Write([]byte(" clear &&" + initCmd + "\n"))
	}
	return &LogicSshWsSession{
		stdinPipe:   stdinP,
		comboOutput: comboWriter,
		session:     sshSession,
		wsConn:      wsConn,
		done:        make(chan struct{}),
		sshDone:     make(chan struct{}),
		isAdmin:     true,
		IsFlagged:   false,
	}, nil
}

func (sws *LogicSshWsSession) Close() {
	sws.closeOnce.Do(func() {
		close(sws.done)
		if sws.session != nil {
			_ = sws.session.Close()
		}
	})
}

func (sws *LogicSshWsSession) Start(quitChan chan bool) {
	go sws.receiveWsMsg(quitChan)
	go sws.sendComboOutput(quitChan)
	if sws.session != nil {
		go func() {
			// Wait returns after the stdout and stderr copy goroutines finish,
			// including when the remote process exits with status 0.
			_ = sws.session.Wait()
			if sws.sshDone != nil {
				close(sws.sshDone)
			}
		}()
	}
}

func (sws *LogicSshWsSession) writeMessage(data []byte) error {
	sws.wsMu.Lock()
	defer sws.wsMu.Unlock()
	if err := sws.wsConn.SetWriteDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return err
	}
	return sws.wsConn.WriteMessage(websocket.TextMessage, data)
}

func (sws *LogicSshWsSession) writeControl(messageType int, data []byte) error {
	// Gorilla serializes control frames and includes that wait in the deadline.
	return sws.wsConn.WriteControl(messageType, data, time.Now().Add(time.Second))
}

// WriteClose sends a close frame with the control write deadline.
func (sws *LogicSshWsSession) WriteClose() error {
	return sws.writeControl(websocket.CloseMessage, nil)
}

func (sws *LogicSshWsSession) receiveWsMsg(exitCh chan bool) {
	defer func() {
		if r := recover(); r != nil {
			global.LOG.Errorf("[A panic occurred during receive ws message, error message: %v", r)
		}
	}()
	wsConn := sws.wsConn
	defer setQuit(exitCh)
	wsConn.SetPingHandler(func(data string) error {
		err := sws.writeControl(websocket.PongMessage, []byte(data))
		if err == websocket.ErrCloseSent {
			return nil
		}
		return err
	})
	wsConn.SetCloseHandler(func(code int, _ string) error {
		_ = sws.writeControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, ""))
		return nil
	})
	for {
		_, wsData, err := wsConn.ReadMessage()
		if err != nil {
			return
		}
		msgObj := WsMsg{}
		if err := json.Unmarshal(wsData, &msgObj); err != nil {
			global.LOG.Errorf("websocket message JSON decoding failed, err: %v", err)
			continue
		}
		switch msgObj.Type {
		case WsMsgResize:
			if msgObj.Cols > 0 && msgObj.Rows > 0 {
				if err := sws.session.WindowChange(msgObj.Rows, msgObj.Cols); err != nil {
					global.LOG.Errorf("ssh pty change windows size failed, err: %v", err)
				}
			}
		case WsMsgCmd:
			decodeBytes, err := base64.StdEncoding.DecodeString(msgObj.Data)
			if err != nil {
				global.LOG.Errorf("websock cmd string base64 decoding failed, err: %v", err)
				continue
			}
			sws.sendWebsocketInputCommandToSshSessionStdinPipe(decodeBytes)
		case WsMsgHeartbeat:
			// 接收到心跳包后将心跳包原样返回，可以用于网络延迟检测等情况
			if err := sws.writeMessage(wsData); err != nil {
				global.LOG.Errorf("ssh sending heartbeat to webSocket failed, err: %v", err)
				return
			}
		}
	}
}

func (sws *LogicSshWsSession) sendWebsocketInputCommandToSshSessionStdinPipe(cmdBytes []byte) {
	if _, err := sws.stdinPipe.Write(cmdBytes); err != nil {
		global.LOG.Errorf("ws cmd bytes write to ssh.stdin pipe failed, err: %v", err)
	}
}

func (sws *LogicSshWsSession) sendComboOutput(exitCh chan bool) {
	defer setQuit(exitCh)

	tick := time.NewTicker(time.Millisecond * time.Duration(60))
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			if err := sws.flushComboOutput(); err != nil {
				return
			}
		case <-sws.sshDone:
			_ = sws.flushComboOutput()
			return
		case <-sws.done:
			return
		}
	}
}

func (sws *LogicSshWsSession) flushComboOutput() error {
	// Drain releases the buffer lock before any WebSocket writer can block.
	bs := sws.comboOutput.Drain()
	if len(bs) == 0 {
		return nil
	}
	wsData, err := json.Marshal(WsMsg{
		Type: WsMsgCmd,
		Data: base64.StdEncoding.EncodeToString(bs),
	})
	if err != nil {
		global.LOG.Errorf("encoding combo output to json failed, err: %v", err)
		return err
	}
	err = sws.writeMessage(wsData)
	if err != nil {
		global.LOG.Errorf("ssh sending combo output to webSocket failed, err: %v", err)
	}
	return err
}

func setQuit(ch chan bool) {
	ch <- true
}
