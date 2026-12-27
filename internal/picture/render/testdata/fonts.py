# Makes the fonts of the tests: python3 fonts.py, with fonttools installed.
# Every glyph is a box, so the pixels tell which font a character is from.
from fontTools.fontBuilder import FontBuilder
from fontTools.pens.ttGlyphPen import TTGlyphPen


def font(path, family, style, weight, chars, height, width=1000, japanese=None):
    pen = TTGlyphPen(None)
    pen.moveTo((0, 0))
    pen.lineTo((0, height))
    pen.lineTo((width, height))
    pen.lineTo((width, 0))
    pen.closePath()
    fb = FontBuilder(1000, isTTF=True)
    fb.setupGlyphOrder([".notdef", "box"])
    fb.setupCharacterMap({ord(c): "box" for c in chars})
    fb.setupGlyf({".notdef": TTGlyphPen(None).glyph(), "box": pen.glyph()})
    fb.setupHorizontalMetrics({".notdef": (width, 0), "box": (width, 0)})
    fb.setupHorizontalHeader(ascent=1000, descent=0)
    names = {"en": family, "ja": japanese} if japanese else family
    fb.setupNameTable({"familyName": names, "styleName": style, "psName": f"{family}-{style}".replace(" ", "")})
    fb.setupOS2(sTypoAscender=1000, usWinAscent=1000, usWeightClass=weight)
    fb.setupPost()
    fb.font["head"].created = fb.font["head"].modified = 0
    fb.save(path)


font("latin.ttf", "Test Latin", "Regular", 400, "abc", 200)
font("japanese-regular.ttf", "Test Japanese", "Regular", 400, "漢字", 400)
font("japanese-bold.ttf", "Test Japanese", "Bold", 700, "漢字", 600)
font("other.ttf", "Test Other", "Regular", 400, "한漢", 800)

font("wide.ttf", "Test Wide", "Regular", 400, "abc", 900, 2000, "幅広")
