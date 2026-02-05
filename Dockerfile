# syntax=docker/dockerfile:1

ARG UBUNTU_VERSION=22.04
ARG FFMPEG_VERSION=8.0.1

FROM ubuntu:${UBUNTU_VERSION} AS ffmpeg-build
ARG FFMPEG_VERSION
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update \
    && apt-get install -y --no-install-recommends software-properties-common ca-certificates \
    && add-apt-repository -y multiverse \
    && apt-get update \
    && apt-get install -y --no-install-recommends \
        autoconf \
        automake \
        build-essential \
        cmake \
        git \
        libfdk-aac-dev \
        libmp3lame-dev \
        libnuma-dev \
        libopus-dev \
        libvorbis-dev \
        libvpx-dev \
        libx264-dev \
        libx265-dev \
        nasm \
        pkg-config \
        yasm \
    && rm -rf /var/lib/apt/lists/*

RUN git clone --depth 1 --branch n${FFMPEG_VERSION} https://github.com/FFmpeg/FFmpeg.git /tmp/ffmpeg
WORKDIR /tmp/ffmpeg
RUN ./configure \
        --prefix=/opt/ffmpeg \
        --disable-debug \
        --disable-doc \
        --enable-gpl \
        --enable-nonfree \
        --enable-libfdk-aac \
        --enable-libmp3lame \
        --enable-libopus \
        --enable-libvorbis \
        --enable-libvpx \
        --enable-libx264 \
        --enable-libx265 \
    && make -j"$(nproc)" \
    && make install

FROM golang:1.25 AS app-build
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/ffmpeg-webui .

FROM ubuntu:${UBUNTU_VERSION}
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates \
        libfdk-aac2 \
        libmp3lame0 \
        libnuma1 \
        libopus0 \
        libvorbis0a \
        libvpx7 \
        libx264-163 \
        libx265-199 \
        libvorbisenc2 \
    && rm -rf /var/lib/apt/lists/*

COPY --from=ffmpeg-build /opt/ffmpeg /opt/ffmpeg
COPY --from=app-build /out/ffmpeg-webui /usr/local/bin/ffmpeg-webui

WORKDIR /app
RUN mkdir -p /app/uploads /app/outputs
ENV PATH="/opt/ffmpeg/bin:${PATH}"
EXPOSE 8000
ENTRYPOINT [ "ffmpeg-webui" ]
