FROM golang:1.24-bookworm AS builder

RUN apt-get update && \
    apt-get install -y --no-install-recommends build-essential ca-certificates && \
    rm -rf /var/lib/apt/lists/*

WORKDIR /src
COPY rule ./rule
COPY voice ./voice

WORKDIR /src/voice
RUN go build -buildvcs=false -tags sherpa -o /out/voice ./main.go ./memory.go

FROM debian:bookworm-slim AS runtime

RUN apt-get update && \
    apt-get install -y --no-install-recommends ca-certificates libstdc++6 libgomp1 libatomic1 && \
    rm -rf /var/lib/apt/lists/*

WORKDIR /app

COPY --from=builder /out/voice /app/voice
COPY voice/models /app/models
COPY voice/data /app/data

ENV VOICE_ADDR=:18080
ENV VOICE_MODELS_DIR=/app/models
ENV VOICE_DATA_DIR=/app/data
ENV LD_LIBRARY_PATH=/app/models/runtime/linux/x86_64-unknown-linux-gnu

EXPOSE 18080

CMD ["/app/voice"]
