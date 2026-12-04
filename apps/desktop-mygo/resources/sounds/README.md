# Sounds

## Incoming-call ringtone

`ringtone.wav`: copy, unchanged, of `assets/audio/ringtone.wav` of the repository (8.688 s, stereo, 48 kHz, 16-bit
PCM, 1 668 174 bytes), decoded from the owner-supplied `universfield-ringtone-088-496414.mp3`
(SHA-256 of the MP3: `22828ecedcfe47f124a5ea0851170baf33f75afb81351b9669d4bb35ca5c6723`).

Licence: NO licence text exists in the repository for this clip (ADR 0015 and `assets/audio/README.md` only say it
was supplied by the owner, who requested it as the ringtone on every app platform). The file name suggests a
stock-audio origin ("universfield"); the owner must confirm the licence terms before a public release.

## Dial key tones

`keytones/dtmf-0.mp3` … `dtmf-9.mp3`, `dtmf-star.mp3`, `dtmf-hash.mp3`: copies, unchanged, of the twelve files the owner
supplied on 2026-12-04 (MP3, 44.1 kHz, joint stereo, 192 kbit/s; each decodes to 182.857 ms). They are played for the
user's ear when a number is dialled (`internal/platform/keytone`); they are never sent to a call.

SHA-256:

```
6a01915b69fbe9a940830e0044299e7085c6a54716b126914521983a422b06c7  dtmf-0.mp3
8e1c54cfc1f72120e7a43f20f45419894ecafc77201ab7d47028439fafa38a38  dtmf-1.mp3
341711918cc3bebbf3737b35681e94d2eaceab20d5fdfb41fcf0d01db811ca7e  dtmf-2.mp3
9fdc8650a51bbaf3588c9b031518adba4b18657a79f09f0e8337ecaa8eb6af6c  dtmf-3.mp3
7f3ded0182ee30ab04249ddd5e226251e3b85079144a95fa5c1f7655396577c4  dtmf-4.mp3
fcca29ddaef27d0678071b71de510d98baf26b4eb169e80e4f7d392f9c9ef17d  dtmf-5.mp3
9fcb69bf5b709eb77c0978a5e08da60a0a8c964dc4e67e169fadf9fa30fcc42a  dtmf-6.mp3
e0d4854614a48082259ae3edd3b3e2daf31978a9180dbc37e8e91e53a9af4486  dtmf-7.mp3
e322ce42182ababe1dde060abae4b3be565d01b4cf030b31e8947bb5cf5f386b  dtmf-8.mp3
243a5736a00bb98d03be3b2b0d3adae1907113ecc9e87547f8e326e9792e6911  dtmf-9.mp3
ccab3c5efeced753596bcefde3cf8d41e25f5638045d5097de91b3320f507973  dtmf-hash.mp3
57ddcc3fe941e0ad1f297062f6922009b7d4ee09fcbb2a0229008f104923e763  dtmf-star.mp3
```

Licence: NO licence text came with these files either; the owner must confirm their origin and terms before a public
release.
