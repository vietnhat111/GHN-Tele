import cairocffi as c, math, subprocess, sys
W,H,N,FPS=640,200,75,25
Z,DX,DY=.8,72,-62   # thu nhỏ cảnh cho vừa dải ngang
def rr(g,x,y,w,h,r):
    g.new_sub_path()
    for cx,cy,a in((x+w-r,y+r,-90),(x+w-r,y+h-r,0),(x+r,y+h-r,90),(x+r,y+r,180)):
        g.arc(cx,cy,r,math.radians(a),math.radians(a+90))
    g.close_path()
def rgb(h): return tuple(int(h[i:i+2],16)/255 for i in(0,2,4))
def fill(g,h,a=1): g.set_source_rgba(*rgb(h),a); g.fill()
ease=lambda t: t*t*(3-2*t)
BARS=[3,2,5,2,3,6,2,4,2,3,5,2,2,6,3,2,4,2,5,3,2,4]
def label(g,x,y,s=1,sh=.12):
    g.save(); g.translate(x,y); g.scale(s,s)
    rr(g,3,5,150,150,8); fill(g,'1c2b45',sh)
    rr(g,0,0,150,150,8); fill(g,'ffffff')
    rr(g,12,13,62,9,3); fill(g,'33415c'); rr(g,12,27,40,7,3); fill(g,'aab4c5')
    rr(g,102,12,36,22,4); g.set_source_rgb(*rgb('33415c')); g.set_line_width(3); g.stroke()
    rr(g,12,45,126,20,4); fill(g,'1f2a40')
    X=14
    for i,b in enumerate(BARS):
        if X+b>137: break
        g.rectangle(X,76,b,34); fill(g,'1f2a40'); X+=b+2.6
    rr(g,12,120,92,7,3); fill(g,'aab4c5'); rr(g,12,133,66,7,3); fill(g,'aab4c5')
    g.restore()
def frame(i):
    i=(i+24)%N; t=i/N; sf=c.ImageSurface(c.FORMAT_RGB24,W,H); g=c.Context(sf)
    g.set_source_rgb(*rgb('eef3fa')); g.paint()
    for k in range(3):                       # chấm nền trôi, khép vòng
        for m in range(-1,8):
            g.arc(m*104+(k%2)*52+104*t*(1 if k%2 else -1),26+k*66,3.5,0,7); fill(g,'d5dfee')
    g.rectangle(0,300*Z+DY,W,60); fill(g,'dbe4f1')
    g.translate(DX,DY); g.scale(Z,Z)
    # xấp tem bên phải
    for k in range(5): label(g,440,210-k*6,.72,.05 if k else .12)
    # tem bay từ khe in sang xấp
    p=ease(min(1,t/.5)); q=ease(max(0,min(1,(t-.55)/.38)))
    x0,y0=175,206
    if t<.55:
        shake=math.sin(i*2.4)*.8 if t<.5 else 0
    else: shake=0
    # thân máy
    rr(g,100,298,304,12,6); fill(g,'1c2b45',.13)
    g.save(); g.translate(shake,0)
    rr(g,110,96,284,204,24); fill(g,'f26a21')
    rr(g,130,286,40,18,6); fill(g,'b94a0c'); rr(g,334,286,40,18,6); fill(g,'b94a0c')
    rr(g,110,96,284,52,24); fill(g,'ff8a45')
    g.rectangle(110,124,284,24); fill(g,'ff8a45')
    rr(g,132,162,240,24,12); fill(g,'8d3408')    # khe
    on=.45+.55*(math.sin(2*math.pi*t*3)*.5+.5) if t<.55 else 1
    g.arc(352,120,8,0,7); fill(g,'2f9e5b' ,on)
    rr(g,136,113,58,13,6); fill(g,'ffffff',.55)
    g.restore()
    # tem nhả ra khỏi khe
    if q==0:
        g.save(); g.rectangle(0,175,W,400); g.clip(); label(g,x0+2,176-150*.9*(1-p)-2,.9); g.restore()
        g.save(); g.translate(shake,0); rr(g,132,162,240,13,6); fill(g,'6f2805'); g.restore()
    else:
        rr(g,132,162,240,13,6); fill(g,'6f2805')
        x=x0+2+(440-x0-2)*q; y=174+(186-174)*q-92*math.sin(math.pi*q); s=.9+(.72-.9)*q
        g.save(); g.translate(x+75*s,y+75*s); g.rotate(math.radians(10*math.sin(math.pi*q))); label(g,-75*s,-75*s,s,.12); g.restore()
    # vệt gió lúc nhả tem
    if t<.5:
        for k in range(3):
            a=max(0,math.sin(math.pi*((t*4+k*.33)%1)))*.5
            rr(g,76-k*4,196+k*26,22-k*3,5,2.5); fill(g,'f26a21',a)
    return sf
if len(sys.argv)>1:
    out=c.ImageSurface(c.FORMAT_RGB24,W*2,H*3); g=c.Context(out)
    for k,i in enumerate((0,10,22,32,50,66)):
        g.set_source_surface(frame(i),(k%2)*W,(k//2)*H); g.paint()
    out.write_to_png('sheet.png')
else:
    f=subprocess.Popen(['ffmpeg','-y','-loglevel','error','-f','rawvideo','-pix_fmt','bgr0','-s',f'{W}x{H}','-r',str(FPS),'-i','-','-an','-c:v','libx264','-preset','veryslow','-crf','23','-pix_fmt','yuv420p','-movflags','+faststart','dangin.mp4'],stdin=subprocess.PIPE)
    for i in range(N): f.stdin.write(bytes(frame(i).get_data()))
    f.stdin.close(); f.wait()
