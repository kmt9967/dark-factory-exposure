"""Listen to the narration with Whisper and compare it with the script."""
import json,re,sys,difflib
from faster_whisper import WhisperModel
f=sys.argv[1]; m=WhisperModel(sys.argv[2] if len(sys.argv)>2 else "base.en",device="cpu",compute_type="int8")
import numpy as np; seg,_=m.transcribe(np.fromfile(f,dtype=np.float32),word_timestamps=True,vad_filter=False); seg=list(seg)
text=" ".join(s.text.strip() for s in seg); print(text)
want=" ".join(c["text"] for s in json.load(open("timeline.json"))["scenes"] for c in s["cues"])
n=lambda t:re.sub(r"[^a-z0-9 ]"," ",t.lower()).split()
a,b=n(want),n(text); r=difflib.SequenceMatcher(None,a,b,autojunk=False); print("\nmatch",round(r.ratio()*100,1),"%")
for op,i,j,k,l in r.get_opcodes():
    if op!="equal": print(op,a[i:j],"->",b[k:l])
