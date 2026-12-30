# Video playback fixture

`playback.mp4` is a generated four-second 320 × 180 test pattern at 12 fps,
with H.264 video and a 440 Hz AAC audio track. It contains no third-party media.
The E2E tests copy it into their disposable filesystem sandbox.

Regenerate from the repository root with an independently installed FFmpeg:

```sh
ffmpeg -hide_banner -loglevel error \
  -f lavfi -i testsrc2=size=320x180:rate=12 \
  -f lavfi -i sine=frequency=440:sample_rate=44100 \
  -t 4 -c:v libx264 -pix_fmt yuv420p -crf 30 \
  -c:a aac -b:a 32k -movflags +faststart \
  e2e/fixtures/media/playback.mp4
```

FFmpeg is not a playback dependency of the application or a dependency of the
normal E2E run.
