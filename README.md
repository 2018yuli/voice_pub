# Voice

独立的极简语音 Web 项目。

项目内默认使用：

- `./models`
- `./data`

当前页面能力：

- 桌面音频共享后做 ASR 识别
- VAD 自动分段，缺失时自动回退固定 6 秒分段
- TTS 测试界面
- 唤醒词测试界面
- PiP 桌面伴侣浮窗

## 界面预览

主页面用于桌面音频采集、识别状态查看，以及 PiP 伴侣联动展示：

![主页预览](imgs/home.png)

在视频播放场景中，PiP 伴侣可以悬浮在桌面上，跟随识别结果提供辅助说明：

![视频场景预览](imgs/ask.png)

## 后续计划

后续会补充 `Ask AI` 能力：根据历史识别结果整理上下文，直接向 AI 提问，让 AI 帮你解释视频里的难点、术语和关键片段，减少来回手动整理问题的成本。

## 运行

Windows 直接执行：

```powershell
.\run.ps1
```

脚本会：

1. 设置 `GOOS=windows`
2. 设置 `GOARCH=amd64`
3. 设置 `CGO_ENABLED=1`
4. 在 `./.runtime` 下构建 `voice.exe`
5. 拷贝 sherpa 运行时 DLL
6. 启动应用

默认地址：

```text
http://127.0.0.1:18080
```

## 打包

Windows：

```powershell
.\scripts\package-windows.ps1
```

Linux：

```bash
./scripts/package-linux.sh
```

Docker：

```powershell
.\scripts\docker-build.ps1 -ImageTag voice:latest
```

说明：

- Windows 脚本输出到 `dist/voice-windows-amd64`
- Linux 脚本输出到 `dist/voice-linux-amd64`
- Docker 脚本会创建临时 `.docker-build` 上下文，并把本地 `rulego` 依赖源码一起带入构建

## VAD 模型

VAD 已从 `rule/rulego-components-voice` 接入到当前独立项目。

默认优先读取：

- `models/vad/ten-vad.onnx`
- `models/vad/silero_vad.onnx`

如果 `models/vad` 不存在，也会回退到：

- `models/ten-vad.onnx`
- `models/silero_vad.onnx`

默认模型类型：

```text
VOICE_VAD_MODEL_TYPE=ten
```

可选值：

- `ten`
- `silero`

如果 VAD 模型不存在，页面会显示 VAD 错误状态，但桌面识别仍可用，会自动回退到固定 6 秒分段。

## 目录

```text
voice/
  models/   # ASR / VAD / TTS / KWS / runtime 模型与运行库
  data/     # 唤醒词、缓存数据
  web/      # 前端页面
```

## 可选环境变量

```text
VOICE_ADDR=:18080
VOICE_MODELS_DIR=./models
VOICE_DATA_DIR=./data
VOICE_ASR_MODEL=funasr_nano_int8
VOICE_KWS_MODEL=kws_wenetspeech_3_3m_mobile
VOICE_TTS_MODEL_NAME=vits_melo_tts_zh_en
VOICE_TTS_MODEL_TYPE=vits
VOICE_VAD_MODEL_TYPE=ten
```

如果不使用 sherpa，也可以切到命令模式：

```text
ASR_PROVIDER=command
RULEGO_VOICE_ASR_COMMAND=your_asr_exe
TTS_PROVIDER=command
RULEGO_VOICE_TTS_COMMAND=your_tts_exe
```
