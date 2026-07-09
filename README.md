# Voice

独立的语音 Web 项目，后端已迁移为 Python 3.8.9 + Flask 2.3.3 + venv 架构。

前端能力保持不变：

- 桌面音频共享后做 ASR 识别
- VAD 自动分段，失败时前端自动回退到固定 6 秒分段
- TTS 测试接口和音频缓存
- 唤醒词 KWS 测试
- PiP 桌面伴随浮窗

## 目录

```text
voice/
  voice_app/
    asr.py       # ASR 独立模块
    kws.py       # 唤醒词 / KWS 独立模块
    vad.py       # VAD 独立模块
    tts.py       # TTS 独立模块
    factory.py   # Flask 路由与应用组装
    config.py    # 环境变量与运行时路径
    memory.py    # 最近音频、识别文本、TTS 缓存状态
  web/           # 前端页面
  models/        # ASR / VAD / TTS / KWS 模型
  data/          # 唤醒词、TTS 缓存数据
  requirements.txt
  run.ps1
```

## 运行

Windows:

```powershell
.\run.ps1
```

脚本会自动创建 `.venv`，安装依赖，并启动：

```text
http://127.0.0.1:18080
```

手动运行:

```powershell
py -3.8 -m venv .venv
.\.venv\Scripts\python.exe -m pip install -r requirements.txt
.\.venv\Scripts\python.exe -m voice_app
```

依赖下载默认使用阿里云 PyPI 镜像，并设置 `NO_PROXY=*` 避免系统隐式代理干扰。如果本机有 7890 代理端口，脚本会优先尝试：

```powershell
$env:PIP_PROXY="http://127.0.0.1:7890"
.\run.ps1
```

也可以切换镜像源：

```powershell
$env:PIP_INDEX_URL="https://pypi.tuna.tsinghua.edu.cn/simple/"
.\run.ps1
```

## API

保留原有前端调用契约：

```text
GET  /api/healthz
GET  /api/voice/asr/status
POST /api/voice/asr
GET  /api/voice/kws/status
POST /api/voice/kws
GET  /api/voice/tts/status
POST /api/voice/tts
GET  /api/voice/audio/<audio_id>
GET  /api/voice/vad/status
POST /api/voice/vad
POST /api/voice/vad/reset
GET  /api/voice/ui/state
POST /api/voice/ui/state
POST /api/voice/ui/reset
```

## 模型

默认使用 `sherpa-onnx==1.13.3`：

- ASR: `models/csukuangfj/sherpa-onnx-funasr-nano-int8-2025-12-30`
- KWS: `models/sherpa-onnx-kws-zipformer-wenetspeech-3.3M-2024-01-01-mobile`
- VAD: `models/vad/ten-vad.onnx`
- TTS: `models/vits-melo-tts-zh_en`

VAD 可切换：

```text
VOICE_VAD_MODEL_TYPE=ten
VOICE_VAD_MODEL_TYPE=silero
```

## 环境变量

```text
VOICE_ADDR=:18080
VOICE_MODELS_DIR=./models
VOICE_DATA_DIR=./data
VOICE_ASR_MODEL=funasr_nano_int8
VOICE_KWS_MODEL=kws_wenetspeech_3_3m_mobile
VOICE_TTS_MODEL_NAME=vits_melo_tts_zh_en
VOICE_TTS_MODEL_TYPE=vits
VOICE_VAD_MODEL_TYPE=ten
VOICE_NUM_THREADS=2
SHERPA_ONNX_PROVIDER=cpu
```

命令模式仍然保留，便于替换具体引擎：

```text
ASR_PROVIDER=command
KWS_PROVIDER=command
TTS_PROVIDER=command
VAD_PROVIDER=command
RULEGO_VOICE_ASR_COMMAND=your_asr_command
RULEGO_VOICE_KWS_COMMAND=your_kws_command
RULEGO_VOICE_TTS_COMMAND=your_tts_command
RULEGO_VOICE_VAD_COMMAND=your_vad_command
```

## 打包

Windows:

```powershell
.\scripts\package-windows.ps1
```

Linux:

```bash
./scripts/package-linux.sh
```

Docker:

```powershell
.\scripts\docker-build.ps1 -ImageTag voice:latest
```
