FROM python:3.8.19-slim-bookworm

ENV PYTHONDONTWRITEBYTECODE=1
ENV PYTHONUNBUFFERED=1

WORKDIR /app

RUN apt-get update && \
    apt-get install -y --no-install-recommends ca-certificates libstdc++6 libgomp1 libatomic1 && \
    rm -rf /var/lib/apt/lists/*

COPY requirements.txt /app/requirements.txt
ARG PIP_INDEX_URL=https://mirrors.aliyun.com/pypi/simple/
RUN python -m pip install --no-cache-dir --upgrade pip && \
    python -m pip install --no-cache-dir \
      -i ${PIP_INDEX_URL} \
      --trusted-host mirrors.aliyun.com \
      --trusted-host pypi.tuna.tsinghua.edu.cn \
      --trusted-host pypi.mirrors.ustc.edu.cn \
      -r /app/requirements.txt

COPY voice_app /app/voice_app
COPY web /app/web
COPY models /app/models
COPY data /app/data

ENV VOICE_ADDR=:18080
ENV VOICE_MODELS_DIR=/app/models
ENV VOICE_DATA_DIR=/app/data
ENV LD_LIBRARY_PATH=/app/models/runtime/linux/x86_64-unknown-linux-gnu

EXPOSE 18080

CMD ["python", "-m", "voice_app"]
