"""Split each sentence into readable captions; time is shared out by length inside the sentence."""
import json,re
T=json.load(open("timeline.json")); caps=[]
def split(t,lim=78):
    if len(t)<=lim: return [t]
    parts=re.split(r"(?<=[.,:;]) ",t); out=[]
    for p in parts:
        if out and len(out[-1])+len(p)+1<=lim: out[-1]+=" "+p
        else: out.append(p)
    res=[]
    for p in out:
        while len(p)>lim:
            k=max(p.rfind(" ",0,len(p)//2+12),1); res.append(p[:k]); p=p[k+1:]
        res.append(p)
    return res
for s in T["scenes"]:
    for c in s["cues"]:
        ps=split(c["text"]); n=sum(len(p)+4 for p in ps); t=c["t0"]
        for i,p in enumerate(ps):
            d=(c["t1"]-c["t0"])*(len(p)+4)/n; caps.append({"t0":round(t,3),"t1":round(t+d+(.12 if i==len(ps)-1 else 0),3),"text":p}); t+=d
json.dump(caps,open("captions.json","w"),indent=1)
f=lambda x:f"{int(x//3600):02}:{int(x%3600//60):02}:{int(x%60):02},{int(x*1000%1000):03}"
open("SUBTITLES.srt","w",encoding="utf-8",newline="\n").write("\n".join(f"{i}\n{f(c['t0'])} --> {f(c['t1'])}\n{c['text']}\n" for i,c in enumerate(caps,1)))
print(len(caps),"captions, longest",max(len(c["text"]) for c in caps),"fastest",round(max(len(c["text"])/(c["t1"]-c["t0"]) for c in caps),1),"chars/s")
