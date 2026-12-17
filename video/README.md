# How the video was made

These are the scripts behind https://youtu.be/hNE3gGnft5c. They are here to be read. They cannot rebuild the film alone, because the screen recordings of the room (about 250 MB) are not in the repository.

1. `narration.json` is the script. `tts.py` speaks it with Kokoro-82M, a synthetic voice that runs on a laptop.
2. `captions.py` times the subtitles to the voice. `bed.py` makes the quiet music from sine waves.
3. `film.html` draws every frame from the recordings, the room's timestamps and the measured numbers in `evidence/measured`. `film.mjs` saves the frames and `deck.mjs` makes the presentation from the same scenes.
4. `build.sh` mixes and encodes. `stt.py` transcribes the finished film, to compare it with the script.
