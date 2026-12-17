"""Narration: Kokoro-82M (Apache-2.0), run locally. One clip per sentence, then one track and its timeline."""
import json, os, sys
from pathlib import Path
import numpy as np, soundfile as sf
os.environ.update(HF_HUB_OFFLINE="1")
from kokoro import KPipeline
V=Path(__file__).resolve().parent; SR=48000; SPEED=float(sys.argv[1]) if len(sys.argv)>1 else 1.03
k=KPipeline(lang_code="a",repo_id="hexgrad/Kokoro-82M"); VOICE=str(V/"voices/am_michael.pt")
LEAD={"hook":.8,"caught":.6}; TAIL={"hook":.8,"title":.6,"seats":.5,"handoff":.8,"product":1.2,"caught":1.0,"results":.6,"cost":.5,"close":3.2}; GAP=.34
def say(t):
    a=np.concatenate([np.asarray(r.audio,dtype=np.float32) for r in k(t,voice=VOICE,speed=SPEED)]); sr=24000
    nz=np.where(np.abs(a)>.004)[0]; a=a[max(nz[0]-int(.02*sr),0):nz[-1]+int(.09*sr)]
    n=len(a)*2; f=np.fft.rfft(a); g=np.zeros(n//2+1,dtype=complex); g[:len(f)]=f; return (np.fft.irfft(g,n)*2).astype(np.float32)
track=[]; pos=0; scenes=[]
def add(x):
    global pos; track.append(x); pos+=len(x)
for name,sents in json.load(open(V/"narration.json",encoding="utf-8")):
    s={"id":name,"start":pos/SR,"cues":[]}; add(np.zeros(int(LEAD.get(name,.25)*SR),np.float32))
    for text,spoken in sents:
        c=say(spoken or text); s["cues"].append({"t0":pos/SR,"t1":(pos+len(c))/SR,"text":text}); add(c); add(np.zeros(int(GAP*SR),np.float32))
    add(np.zeros(int(TAIL.get(name,.3)*SR),np.float32)); s["end"]=pos/SR; scenes.append(s)
a=np.concatenate(track); a/=max(abs(a).max(),1e-6)/.8
sf.write(V/"narration_raw.wav",a,SR); json.dump({"voice":"am_michael","speed":SPEED,"total":pos/SR,"scenes":scenes},open(V/"timeline.json","w"),indent=1)
print(round(pos/SR,1),"s")
for s in scenes: print(f"{s['start']:6.1f} {s['end']:6.1f} {s['id']}")
