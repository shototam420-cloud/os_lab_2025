"""Build the submission PDF with ReportLab and a font with Cyrillic coverage."""
import csv
import os
import sys
from html import escape
from pathlib import Path

from reportlab.graphics.shapes import Drawing, Line, Polygon, Rect, String
from reportlab.lib import colors
from reportlab.lib.pagesizes import A4
from reportlab.lib.styles import ParagraphStyle
from reportlab.pdfbase import pdfmetrics
from reportlab.pdfbase.ttfonts import TTFont
from reportlab.platypus import PageBreak, Paragraph, Preformatted, SimpleDocTemplate, Spacer, Table, TableStyle

root = Path(__file__).resolve().parents[1]
fontdir = Path(os.getenv("LAB_PDF_FONTS", "C:/Windows/Fonts"))
for name, file in (("Regular","arial.ttf"),("Bold","arialbd.ttf"),("Mono","consola.ttf")):
    pdfmetrics.registerFont(TTFont(name, str(fontdir / file)))
navy, blue, pale = map(colors.HexColor, ("#17324c","#196787","#e9f2f8"))
styles = {
    "title": ParagraphStyle("title",fontName="Bold",fontSize=24,leading=28,textColor=navy,spaceAfter=22),
    "section": ParagraphStyle("section",fontName="Bold",fontSize=18,leading=22,textColor=navy,spaceAfter=15),
    "sub": ParagraphStyle("sub",fontName="Bold",fontSize=11,leading=15,textColor=blue,spaceBefore=10,spaceAfter=5),
    "body": ParagraphStyle("body",fontName="Regular",fontSize=11,leading=16,textColor=navy,spaceAfter=10),
    "code": ParagraphStyle("code",fontName="Mono",fontSize=9.2,leading=13,textColor=blue,leftIndent=10,spaceAfter=12),
}

def diagram():
    drawing=Drawing(487,178)
    cells={"API":(0,130),"Authentication":(120,130),"Metadata DB":(242,130),"Backup + WAL":(365,130),
           "Local SSD Cache":(0,72),"S3 Object Storage":(242,72),"Cold Tier":(365,72),"Metrics + Audit":(120,13)}
    def edge(x,y,X,Y):
        drawing.add(Line(x,y,X,Y,strokeColor=blue))
        import math
        angle=math.atan2(Y-y,X-x)
        drawing.add(Polygon([X,Y,X-6*math.cos(angle-.52),Y-6*math.sin(angle-.52),
                            X-6*math.cos(angle+.52),Y-6*math.sin(angle+.52)],fillColor=blue,strokeColor=None))
    for a,b in [(0,120),(120,242),(242,365)]:
        edge(a+104,147,b,147)
    edge(52,130,52,106)
    edge(294,130,294,106)
    edge(104,89,242,89)
    edge(346,89,365,89)
    edge(109,72,135,47)
    edge(247,72,216,47)
    for title,(x,y) in cells.items():
        drawing.add(Rect(x,y,104,34,rx=5,ry=5,fillColor=pale,strokeColor=blue))
        drawing.add(String(x+52,y+13,title,fontName="Regular",fontSize=9,textAnchor="middle",fillColor=navy))
    return drawing

def observed():
    if len(sys.argv)<2:
        return [Paragraph("CSV измерений не подключён. Данные и ранги инструментов не подставлялись.",styles["body"])]
    p=Path(sys.argv[1])
    with p.open(encoding="utf-8",newline="") as f:
        rows=list(csv.DictReader(f))
    full=any(int(r["workers"])==4 and r["workload"]=="B1" and int(r["size"])==64*1048576 for r in rows)
    size=64*1048576 if full else 1048576
    label="Полный профиль, 64 МиБ" if full else "Проверочный профиль, 1 МиБ"
    data=[["Инструмент","Запись, МиБ/с","Первое чтение","Повтор","B5 p95, мс"]]
    def value(tool,kind,metric,cache=None):
        for r in rows:
            if r["tool"]!=tool or r["workload"]!=kind or r["workers"]!="1":
                continue
            if kind!="B5" and int(r["size"])!=size:
                continue
            if cache is not None and r["cache"] not in cache:
                continue
            if r[metric]:
                return f"{float(r[metric]):.2f}"
        return "-"
    for tool in ("s3fs","goofys","api"):
        data.append([tool,value(tool,"B1","mib_s"),value(tool,"B2","mib_s",("cold","first")),
                     value(tool,"B2","mib_s",("warm","repeat")),value(tool,"B5","p95")])
    table=Table(data,colWidths=[88,109,105,83,102])
    table.setStyle(TableStyle([("FONTNAME",(0,0),(-1,-1),"Regular"),
        ("FONTNAME",(0,0),(-1,0),"Bold"),("FONTSIZE",(0,0),(-1,-1),9),
        ("BACKGROUND",(0,0),(-1,0),pale),("TEXTCOLOR",(0,0),(-1,-1),navy),
        ("LINEBELOW",(0,0),(-1,0),0.8,blue),("BOTTOMPADDING",(0,0),(-1,-1),8)]))
    present={r["tool"] for r in rows if r["workload"]=="B1" and r["mib_s"]}
    return [Paragraph(label+" · 1 worker · чтение также в МиБ/с",styles["sub"]),table,Spacer(1,9),
            Paragraph("Полные таблицы, графики и журнал запуска находятся рядом с raw.csv. " +
                      ("Данные есть для трёх инструментов. " if len(present)==3 else "Некоторые инструменты не представлены в этом прогоне. ") +
                      ("Выводы ограничены конкретным стендом." if full else "Проверочный профиль не заменяет пять повторов полной матрицы."),styles["body"])]

def charts():
    if len(sys.argv)<2:
        return [Paragraph("Подключите summary.csv для построения графиков.",styles["body"])]
    with Path(sys.argv[1]).open(encoding="utf-8",newline="") as f:
        rows=list(csv.DictReader(f))
    size=max((int(r["size"]) for r in rows if r["workload"]=="B1"),default=0)
    count=max((int(r["cache"]) for r in rows if r["workload"]=="B4"),default=0)
    tools=("s3fs","goofys","api")
    palette=dict(zip(tools,map(colors.HexColor,("#a56433","#4e70b4","#147d91"))))
    choices=[
        ("B1. Последовательная запись, МиБ/с","B1","mib_s",lambda r:int(r["size"])==size),
        ("B4. Чтение мелких объектов, p95 мс","B4","p95",lambda r:int(r["cache"])==count),
        ("B5. Случайное чтение, операций/с","B5","ops_s",lambda r:True),
    ]
    result=[]
    for title,work,metric,qualifies in choices:
        d=Drawing(487,117)
        d.add(String(0,101,title,fontName="Bold",fontSize=11,fillColor=blue))
        values={r["tool"]:float(r[metric]) for r in rows if r["workers"]=="1"
                and r["workload"]==work and r[metric] and qualifies(r)}
        high=max(values.values(),default=1) or 1
        for i,tool in enumerate(tools):
            y=72-i*25
            d.add(String(0,y+3,tool,fontName="Regular",fontSize=10,fillColor=navy))
            if tool not in values:
                d.add(String(70,y+3,"нет измерений",fontName="Regular",fontSize=9,fillColor=blue))
                continue
            val=values[tool]
            width=335*val/high
            d.add(Rect(70,y,width,14,strokeColor=None,fillColor=palette[tool]))
            d.add(String(77+width,y+3,f"{val:.2f}",fontName="Regular",fontSize=9,fillColor=navy))
        result.append(d)
    return result

story=[]
code=None
section=0
for line in (root/"docs/report.md").read_text(encoding="utf-8").splitlines():
    if line=="#code":
        code=[]
    elif line=="#end":
        story.append(Preformatted("\n".join(code),styles["code"]))
        code=None
    elif code is not None:
        code.append(line)
    elif line=="#diagram":
        story.append(diagram())
    elif line=="#results":
        story.extend(observed())
    elif line=="#charts":
        story.extend(charts())
    elif line.startswith("# "):
        story.append(Paragraph(escape(line[2:]),styles["title"]))
    elif line.startswith("## "):
        if section:
            story.append(PageBreak())
        section+=1
        story.append(Paragraph(escape(line[3:]),styles["section"]))
    elif line.startswith("### "):
        story.append(Paragraph(escape(line[4:]),styles["sub"]))
    elif line:
        story.append(Paragraph(escape(line.replace("—","-").replace("–","-")),styles["body"]))

def frame(c,doc):
    c.setFont("Regular",8)
    c.setFillColor(blue)
    c.setStrokeColor(pale)
    c.drawString(54,806,"ОСИС / Лабораторный отчёт")
    c.line(54,795,541,795)
    c.line(54,43,541,43)
    c.drawString(54,29,"FUSE / SQLITE / S3")
    c.drawRightString(541,29,f"{doc.page:02d}")

dest=root/"docs/report.pdf"
SimpleDocTemplate(str(dest),pagesize=A4,leftMargin=48,rightMargin=48,topMargin=64,bottomMargin=60,
  title="FUSE + SQLite, S3 Benchmark и Hybrid Storage").build(story,onFirstPage=frame,onLaterPages=frame)
