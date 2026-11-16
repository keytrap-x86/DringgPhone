# Incoming-call ringtone

`ringtone.mp3` is the user-supplied `universfield-ringtone-088-496414.mp3`, copied unchanged.
SHA-256: `22828ecedcfe47f124a5ea0851170baf33f75afb81351b9669d4bb35ca5c6723`.

`ringtone.wav` is the same 8.688-second clip decoded to stereo, 48 kHz, 16-bit little-endian PCM
for native Windows playback, Linux playback helpers, and iOS CallKit. Regenerate from the repository root:

```sh
ffmpeg -i assets/audio/ringtone.mp3 -map_metadata -1 -c:a pcm_s16le -ar 48000 assets/audio/ringtone.wav
```

Desktop embeds the WAV in the executable; the iOS app bundles the WAV as a main-bundle resource.
Android and native macOS bundle copies of the original MP3 in their platform resource directories.
When replacing this clip, update those copies as well. No runtime access to the original Downloads file is needed.
