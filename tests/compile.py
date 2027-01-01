import os,subprocess,pathlib,sys,concurrent.futures
P=pathlib.Path
root=P(__file__).resolve().parents[1]
v=P(os.environ["VERILATOR_ROOT"])/'include'
name=sys.argv[1]
extra=sys.argv[3:]
if name=="scope" and "scope.v" not in extra: extra.append("scope.v")
out=P("sim_"+name).resolve()
out.mkdir(exist_ok=True)
def run(args): subprocess.run(args,check=True)
run(["verilator_bin","--cc","--top-module",name,"-Wno-fatal","--Mdir",str(out),*map(str,(root/"rtl").glob("*.v")),*[str(root/"tests"/s) for s in extra]])
def cc(src):
    obj=out/(src.stem+".o")
    if not obj.exists() or obj.stat().st_mtime<src.stat().st_mtime or src.parent!=v:
        run(["g++","-std=c++20","-O2","-Wno-attributes","-I"+str(v),"-I"+str(v/"vltstd"),"-I"+str(out),"-c",str(src),"-o",str(obj)])
    return str(obj)
sources=[v/"verilated.cpp",v/"verilated_threads.cpp",root/"tests"/sys.argv[2],*out.glob("*.cpp")]
with concurrent.futures.ThreadPoolExecutor(5) as pool:
    run(["g++","-o",name+".exe",*pool.map(cc,sources),"-lws2_32","-latomic"])
