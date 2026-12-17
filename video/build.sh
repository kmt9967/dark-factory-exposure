# Mixes voice and bed, sets loudness, joins sound and picture, writes the upload copy. Run after tts.py, captions.py, bed.py, film.mjs all
set -e; cd "$(dirname "$0")"
D=$(python -c "import json;print(round(json.load(open('timeline.json'))['total'],3))")
ffmpeg -y -loglevel error -i narration_raw.wav -af "highpass=f=75,equalizer=f=220:t=q:w=1:g=-1.5,equalizer=f=3400:t=q:w=1.2:g=2,acompressor=threshold=-20dB:ratio=2.6:attack=8:release=140:makeup=2,alimiter=limit=0.8" -ar 48000 -ac 1 voice.wav
ffmpeg -y -loglevel error -i voice.wav -i bed.wav -filter_complex "[0:a]asplit=2[v][k];[1:a]volume=0.13[m];[m][k]sidechaincompress=threshold=0.03:ratio=3:attack=80:release=900[md];[v]pan=stereo|c0=c0|c1=c0[vs];[vs][md]amix=inputs=2:normalize=0:duration=longest,afade=t=in:d=1,afade=t=out:st=$(python -c "print($D-2.4)"):d=2.4[o]" -map "[o]" -ar 48000 mix.wav
J=$(ffmpeg -hide_banner -nostats -i mix.wav -af loudnorm=I=-16:TP=-1.6:LRA=9:print_format=json -f null - 2>&1 | sed -n '/^{/,/^}/p'); g(){ echo "$J" | python -c "import sys,json;print(json.load(sys.stdin)['$1'])"; }
ffmpeg -y -loglevel error -i mix.wav -af "loudnorm=I=-16:TP=-1.6:LRA=9:measured_I=$(g input_i):measured_TP=$(g input_tp):measured_LRA=$(g input_lra):measured_thresh=$(g input_thresh):offset=$(g target_offset):linear=true" -ar 48000 -c:a pcm_s16le VOICEOVER_MIX.wav
ffmpeg -y -loglevel error -i voice.wav -af loudnorm=I=-16:TP=-1.6 -ar 48000 VOICEOVER.wav
ffmpeg -y -loglevel error -i picture.mp4 -i VOICEOVER_MIX.wav -map 0:v -map 1:a -vf "fade=t=in:d=0.3,fade=t=out:st=$(python -c "print($D-0.7)"):d=0.7" -c:v libx264 -preset slow -crf 16 -pix_fmt yuv420p -color_primaries bt709 -color_trc bt709 -colorspace bt709 -r 30 -g 60 -c:a aac -b:a 256k -ar 48000 -movflags +faststart -t $D FINAL_DEMO.mp4
ffprobe -v error -show_entries stream=codec_name,width,height,r_frame_rate,sample_rate,channels,display_aspect_ratio,nb_frames:format=duration,bit_rate,size -of compact FINAL_DEMO.mp4
ffmpeg -hide_banner -nostats -i FINAL_DEMO.mp4 -af ebur128=peak=true -f null - 2>&1 | grep -E "^ +(I|LRA|Peak):"
ffmpeg -hide_banner -nostats -i FINAL_DEMO.mp4 -vf blackdetect=d=0.5:pix_th=0.02 -af silencedetect=n=-50dB:d=2 -f null - 2>&1 | grep -E "black_start|silence_(start|end)" || echo "no black or silent gaps"
