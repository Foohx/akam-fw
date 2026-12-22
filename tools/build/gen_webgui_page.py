#!/usr/bin/env python3
"""Generate webgui_page.h from webgui.html (byte array for webgui.c)."""
import sys

src_path, out_path = sys.argv[1], sys.argv[2]
data = open(src_path, "rb").read()
with open(out_path, "w") as f:
    f.write("/* Generated from webgui.html by tools/build/gen_webgui_page.py - do not edit. */\n")
    f.write("static const unsigned char index_html[] = {\n")
    for i in range(0, len(data), 16):
        f.write(",".join(str(b) for b in data[i:i + 16]) + ",\n")
    f.write("0};\n")
    f.write("static const unsigned int index_html_len = %d;\n" % len(data))
