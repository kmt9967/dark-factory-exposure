"""A quiet bed for the narration: three slow chords, made from sine waves. Own work, no samples."""
import numpy as np, json, soundfile as sf
SR=48000; T=json.load(open('timeline.json'))['total']; n=int(T*SR); out=np.zeros((n,2),np.float32); rng=np.random.default_rng(4)
CH=[[110,164.81,220,261.63,329.63],[87.31,174.61,220,261.63,349.23],[130.81,196,246.94,293.66,392],[98,146.83,196,246.94,293.66]]; L=12.0; k=0; t0=0.0
while t0<T:
    m=int((L+6)*SR); t=np.arange(m)/SR; env=np.clip(t/4,0,1)*np.clip((L+6-t)/6,0,1); env=env*env*(3-2*env)
    for f in CH[k%4]:
        for s in(0,1):
            d=f*(1+rng.uniform(-.0015,.0015)); w=np.sin(2*np.pi*d*t+rng.uniform(0,6.28))+.25*np.sin(4*np.pi*d*t)+.08*np.sin(6*np.pi*d*t)
            a=int(t0*SR); e=min(n,a+m); out[a:e,s]+=(w*env*(110/f)**.5*(1+.15*np.sin(2*np.pi*.13*t+s)))[:e-a].astype(np.float32)
    t0+=L; k+=1
sf.write('bed.wav',out/np.abs(out).max()*.5,SR)
