#!/usr/bin/env python3
"""Check the observatory's text token pairs against WCAG AA."""
import sys

LIGHT = {
    "paper": "#F5F3ED",
    "raised": "#FBFAF6",
    "ink": "#232420",
    "muted": "#5E6058",
    "faint": "#696B63",
    "accent": "#A33729",
    "accent-strong": "#7E2A1F",
    "moss-ink": "#5F6855",
    "rule-strong": "#B9B5A8",
}
DARK = {
    "paper": "#171815",
    "raised": "#1F201C",
    "ink": "#E9E6DC",
    "muted": "#B4B1A5",
    "faint": "#9A978C",
    "accent": "#E0715C",
    "accent-strong": "#F08A74",
    "moss-ink": "#9AA48C",
    "rule-strong": "#4A4B43",
}
PAIRS = [
    ("ink", "paper"), ("muted", "paper"), ("faint", "paper"),
    ("accent", "paper"), ("accent", "raised"), ("moss-ink", "paper"),
    ("ink", "raised"),
]

def lum(h):
    h = h.lstrip("#")
    c = [int(h[i:i+2], 16) / 255 for i in (0, 2, 4)]
    c = [x / 12.92 if x <= 0.04045 else ((x + 0.055) / 1.055) ** 2.4 for x in c]
    return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2]

def ratio(a, b):
    x, y = sorted((lum(a), lum(b)), reverse=True)
    return (x + 0.05) / (y + 0.05)

bad = 0
for name, tokens in (("light", LIGHT), ("dark", DARK)):
    print(f"[{name}]")
    for fg, bg in PAIRS:
        r = ratio(tokens[fg], tokens[bg])
        flag = "ok" if r >= 4.5 else "LOW"
        print(f"  {fg:14} on {bg:8} {r:5.2f}:1  {flag}")
        if r < 4.5:
            bad += 1
sys.exit(1 if bad else 0)
