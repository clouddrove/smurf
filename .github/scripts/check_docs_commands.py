# Checks every "smurf ..." line in the docs against the help text of the real binary.
# Usage: check_docs_commands.py PATH_TO_SMURF DOCS_DIRECTORY
import re,subprocess,sys,glob,functools
exe,root=sys.argv[1:]
@functools.lru_cache(None)
def help_(c): 
    r=subprocess.run([exe,*c,"--help"],capture_output=True,text=True); return r.stdout+r.stderr
@functools.lru_cache(None)
def subs(c):
    m=re.search(r"Available Commands:\n(.*?)\n\n",help_(c),re.S); return set(re.findall(r"^  (\S+)",m[1],re.M)) if m else set()
bad=n=0
for f in sorted(glob.glob(root+"/*.md")):
    t=open(f).read(); t=re.sub(r"\\\n\s*"," ",t)
    for b in re.findall(r"```\w*[^\n]*\n(.*?)```",t,re.S):
        for l in b.split("\n"):
            m=re.search(r"(?:^|\s|\(|\$ )smurf ((?:sdkr|selm|stf|deploy|init|mcp|version|completion)\b.*)",l.split(" #")[0])
            if not m or "<command>" in l: continue
            w=re.split(r"\s+[|>]|\s+2>|&&|;",m[1])[0].split(); c=(w[0],); i=1
            while i<len(w) and w[i] in subs(c): c+=(w[i],); i+=1
            if subs(c) and i<len(w) and not w[i].startswith(("-","[","<")): print(f"{f}: unknown command: smurf {m[1]}"); bad+=1
            h=help_(c); n+=1
            for x in w[i:]:
                if x.startswith("-") and len(x)>1 and x!="--":
                    k=x.split("=")[0].strip("'\"")
                    if not re.search(r"(^|[\s,])"+re.escape(k)+r"(?=[\s,=\[]|$)",h,re.M): print(f"{f}: {k} is not a flag of smurf {' '.join(c)}: {l.strip()}"); bad+=1
print(n,"commands checked,",bad,"problems"); sys.exit(bad>0)
