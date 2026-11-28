#!/usr/bin/env python3
"""Builds Windows resource objects (.syso) holding the app icon, so Go links the icon into the .exe."""
import struct, sys

def u16(s): return s.encode('utf-16-le') + b'\0\0'
def pad4(b): return b + b'\0' * ((-len(b)) % 4)
def vnode(key, value=b'', typ=1, vlen=None, children=b''):
    k = u16(key)
    head = struct.pack('<HHH', 0, len(value) // 2 if vlen is None else vlen, typ) + k
    body = pad4(head)
    if value: body += value
    body = pad4(body) + children if children else body
    body = struct.pack('<H', len(body)) + body[2:]
    return pad4(body)

def version_info():
    info = [('CompanyName', 'Terafort'), ('FileDescription', 'FAI DeskLink'),
            ('FileVersion', '2.0.0.0'), ('InternalName', 'FAI DeskLink'), ('LegalCopyright', 'Copyright (c) Terafort'),
            ('OriginalFilename', 'KMShare.exe'), ('ProductName', 'FAI DeskLink'), ('ProductVersion', '2.0.0.0')]
    strs = b''.join(vnode(k, u16(v)) for k, v in info)
    table = vnode('040904B0', children=strs, vlen=0)
    sfi = vnode('StringFileInfo', children=table, vlen=0)
    var = vnode('Translation', struct.pack('<HH', 0x409, 0x4B0), typ=0, vlen=4)
    vfi = vnode('VarFileInfo', children=var, vlen=0)
    ffi = struct.pack('<IIIIIIIIIIIII', 0xFEEF04BD, 0x10000, 0x00010006, 0, 0x00010006, 0, 0x3F, 0, 4, 1, 0, 0, 0)
    root = vnode('VS_VERSION_INFO', ffi, typ=0, vlen=52, children=sfi + vfi)
    return root

MANIFEST = b'''<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
<assemblyIdentity type="win32" name="Terafort.KMShare" version="2.0.0.0"/>
<description>FAI DeskLink</description>
<trustInfo xmlns="urn:schemas-microsoft-com:asm.v3"><security><requestedPrivileges><requestedExecutionLevel level="asInvoker" uiAccess="false"/></requestedPrivileges></security></trustInfo>
<compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1"><application>
<supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/></application></compatibility>
<application xmlns="urn:schemas-microsoft-com:asm.v3"><windowsSettings><dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true</dpiAware></windowsSettings></application>
</assembly>'''

def build(ico_path, machine, reltype):
    ico = open(ico_path, 'rb').read()
    _, _, n = struct.unpack('<HHH', ico[:6])
    images, group = [], b''
    for i in range(n):
        w, h, cc, _, planes, bpp, size, off = struct.unpack('<BBBBHHII', ico[6+16*i:22+16*i])
        images.append(ico[off:off+size])
        group += struct.pack('<BBBBHHIH', w, h, cc, 0, planes, bpp, size, i + 1)
    group = struct.pack('<HHH', 0, 1, n) + group
    # resources: (type, id, data)
    res = [(3, i + 1, d) for i, d in enumerate(images)] + [(14, 1, group), (16, 1, version_info()), (24, 1, MANIFEST)]
    types = sorted({r[0] for r in res})
    # layout: root dir | type dirs | name dirs | lang dirs | data entries | data
    def dsize(k): return 16 + 8 * k
    root = dsize(len(types))
    tdirs, off = {}, root
    for t in types:
        tdirs[t] = off; off += dsize(len([r for r in res if r[0] == t]))
    ndirs = {}
    for r in res:
        ndirs[(r[0], r[1])] = off; off += dsize(1)
    dentries = {}
    for r in res:
        dentries[(r[0], r[1])] = off; off += 16
    datas, dpos = {}, off
    blob = b''
    for r in res:
        pad = (-len(blob)) % 8
        blob += b'\0' * pad
        datas[(r[0], r[1])] = dpos + len(blob)
        blob += r[2]
    sec = bytearray()
    def direct(k): return struct.pack('<IIHHHH', 0, 0, 0, 0, 0, k)
    sec += direct(len(types))
    for t in types: sec += struct.pack('<II', t, 0x80000000 | tdirs[t])
    relocs = []
    for t in types:
        names = sorted(r[1] for r in res if r[0] == t)
        sec += direct(len(names))
        for nm in names: sec += struct.pack('<II', nm, 0x80000000 | ndirs[(t, nm)])
    for r in res:
        sec += direct(1) + struct.pack('<II', 0x409, dentries[(r[0], r[1])])
    for r in res:
        k = (r[0], r[1])
        relocs.append(len(sec))
        sec += struct.pack('<IIII', datas[k], len(r[2]), 0, 0)
    assert len(sec) == dpos
    sec += blob
    while len(sec) % 4: sec += b'\0'
    ptr_raw = 20 + 40
    ptr_rel = ptr_raw + len(sec)
    ptr_sym = ptr_rel + 10 * len(relocs)
    out = struct.pack('<HHIIIHH', machine, 1, 0, ptr_sym, 1, 0, 0)
    out += struct.pack('<8sIIIIIIHHI', b'.rsrc', 0, 0, len(sec), ptr_raw, ptr_rel, 0, len(relocs), 0, 0x40000040)
    out += bytes(sec)
    for r in relocs: out += struct.pack('<IIH', r, 0, reltype)
    out += struct.pack('<8sIhHBB', b'.rsrc', 0, 1, 0, 3, 0)  # section symbol
    out += struct.pack('<I', 4)  # empty string table
    return out

if __name__ == '__main__':
    ico, outdir = sys.argv[1], sys.argv[2]
    open(f'{outdir}/rsrc_windows_amd64.syso', 'wb').write(build(ico, 0x8664, 3))
    open(f'{outdir}/rsrc_windows_arm64.syso', 'wb').write(build(ico, 0xAA64, 2))
