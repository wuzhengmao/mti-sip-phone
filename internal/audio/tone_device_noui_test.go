//go:build noui

package audio

// 振铃设备切换（网页配置页 → 后续振铃走新设备）的回归测试。
//
// 用假后端记录 PlayTone 收到的设备 ID，不打开任何声卡；构建标签与
// 仅托盘无 UI 版一致，保证该构建路径下这条链路被覆盖。

import (
	"testing"

	"mti-sip-phone/internal/core"
	"mti-sip-phone/internal/media"
)

type toneDeviceBackend struct {
	toneDevices []string
	tones       []*wavPCM
	stopTone    int
}

func (b *toneDeviceBackend) Devices() ([]core.AudioDevice, []core.AudioDevice) {
	return nil, nil
}

func (b *toneDeviceBackend) Start(string, string, *media.Engine, Preprocess) error {
	return nil
}

func (b *toneDeviceBackend) Stop() {}

func (b *toneDeviceBackend) PlayTone(tone *wavPCM, loop bool, deviceID string) error {
	b.tones = append(b.tones, tone)
	b.toneDevices = append(b.toneDevices, deviceID)
	return nil
}

func (b *toneDeviceBackend) StopTone() { b.stopTone++ }

func (b *toneDeviceBackend) Close() {}

// newToneTestManager 构造只连假后端的管理器（与 NewManager 的初始化路径
// 不同：不探测真实音频服务，worker 队列照常运行）。
func newToneTestManager(b Backend) *Manager {
	m := &Manager{
		backend:    b,
		cmds:       make(chan func(), 8),
		workerDone: make(chan struct{}),
		readyCh:    make(chan struct{}),
	}
	m.initDone = true
	go m.runWorker()
	return m
}

// flushToneQueue 等队列里此前的命令全部执行完（入队一个屏障命令）。
func flushToneQueue(t *testing.T, m *Manager) {
	t.Helper()
	done := make(chan struct{})
	m.enqueue(func() { close(done) })
	<-done
}

// TestRingSpeakerSwitchAppliesToNextRing 网页配置页修改振铃设备后，
// 后续振铃必须走新设备；挂断音仍走当前扬声器（不走振铃设备）。
func TestRingSpeakerSwitchAppliesToNextRing(t *testing.T) {
	fb := &toneDeviceBackend{}
	m := newToneTestManager(fb)
	defer m.Close()
	ctl := NewControl(m) // 与 core.PatchAudio 注入的是同一个适配器

	ctl.SetRingSpeaker("ring-A")
	m.PlayRing()
	flushToneQueue(t, m)
	if got := fb.toneDevices[len(fb.toneDevices)-1]; got != "ring-A" {
		t.Fatalf("首次振铃设备 = %q，期望 ring-A", got)
	}
	if fb.tones[len(fb.tones)-1] != ringtone {
		t.Fatal("首次振铃播放的不是 ringtone 资源")
	}

	// 网页配置页改振铃设备（core.PatchAudio → AudioControl.SetRingSpeaker）
	ctl.SetRingSpeaker("ring-B")
	m.StopRing()
	m.PlayRing()
	flushToneQueue(t, m)
	if got := fb.toneDevices[len(fb.toneDevices)-1]; got != "ring-B" {
		t.Fatalf("修改后振铃设备 = %q，期望 ring-B（后续振铃要走新设备）", got)
	}

	// 挂断音走扬声器，不走振铃设备。
	ctl.SetSpeaker("speaker-X")
	m.PlayHangup()
	flushToneQueue(t, m)
	if got := fb.toneDevices[len(fb.toneDevices)-1]; got != "speaker-X" {
		t.Fatalf("挂断音设备 = %q，期望 speaker-X（挂断音走扬声器）", got)
	}
	if fb.tones[len(fb.tones)-1] != hangup {
		t.Fatal("挂断时播放的不是 hangup 资源")
	}
	if fb.stopTone == 0 {
		t.Fatal("StopRing 没有下发到后端")
	}
}
