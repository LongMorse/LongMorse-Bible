# Plan: Five Day Bible Reading Schedule (2027)

*   **Status:** Proposed — Future (schedule extracted)
*   **Date:** 2026-12-28
*   **Parent Plan:** [Non-Sequential Reading Plans](./reading-plans.md)
*   **Credit / Source:** **Five Day Bible Reading Program (2027 Edition)**, Lower Light Publications — [https://www.fivedaybiblereading.com/five-day-bible-reading-schedule/](https://www.fivedaybiblereading.com/five-day-bible-reading-schedule/)

--------------------------------------------------------------------------------

## Attribution Requirement

Any plugin UI or `GET /v1/help` entry exposing this reading plan must credit **Lower Light Publications / Five Day Bible Reading Program** and link to `https://www.fivedaybiblereading.com/five-day-bible-reading-schedule/`.

## Plan Characteristics

*   **Structure:** 52 weeks × 5 readings per week = **260 daily entries** (2027 weekly calendar: Week 1 `Jan 3–9` through Week 52 `Dec 26–Jan 1`).
*   **Ordering rule:** Emit each day's passages in the **exact order listed** (for example, Chronicles before Kings when listed first, Jeremiah chapters in chronological order such as `27, 28, 29, 24`, Psalms interleaved historically such as `51, 32`).
*   **Granularity:** Whole chapters only (`VerseFrom = 0, VerseTo = 0` for every `PassageRef`). Each **semicolon-delimited item** is one `PlanReading` (`unit`), preserving exact listed chapter order inside `Ranges` (for example, `Jeremiah 27, 28, 29, 24` is 1 unit with 4 `Ranges`: `jer/27`, `jer/28`, `jer/29`, `jer/24`; `Ps 51, 32` is 1 unit with 2 `Ranges`).
*   **Tracks:**
    *   `full` — Entire Bible (all `PlanReading` entries for each day).
    *   `nt` — New Testament only (during JSON conversion, tag OT readings `["full"]` and NT readings `["full", "nt"]` in `PlanReading.Tracks` so empty-slice "all tracks" semantics do not leak OT readings into `nt`).
*   **Source PDF note:** In the source printable PDF (`2027-Five-Day-Bible-Reading-Schedule-Black-and-White.pdf`, used for extraction only — no runtime or test dependency), page 1 prints **Weeks 37–52** (plus the Weekly Progress Register) and page 2 prints **Weeks 1–36** for bi-fold booklet layout. Below, all 52 weeks are aligned in strict **Week 1 → Week 52** order.

## Implementation Notes

*   Convert the schedule below into an embedded JSON file (`internal/plans/five-day-2027.json`) using lowercase 3-letter USX codes (`gen`, `exo`, …, `rev`). Mixed source abbreviations (`Genesis`/`Gen`, `1 Chr`/`1 Chron`, `Ps`/`Psalm`/`Psalms`, `2 Kin`/`2 Kings`, `Matt`/`Matthew`, `Cor`/`Corinthians`) are normalized to USX codes, and bare multi-chapter book names (`Haggai`, `Malachi`) expand to all chapters of that book.
*   Add an automated unit test verifying:
    *   Exactly 52 weeks × 5 days = 260 entries.
    *   Every `PlanReading` has `len(Ranges) > 0` and shares a single `Book` across `Ranges`.
    *   Every `PassageRef` uses a valid Protestant USX book code and in-range chapter number.
    *   All 1,189 Protestant chapters appear in the plan exactly once.
    *   Every `PlanReading.ID` is unique within its `PlanEntry` and stays identical for NT readings across `full` and `nt` tracks.
*   Expose as `canonicalWorkId: "reading-plan/five-day-2027"` (`topBarNavDepth: 3`, prerequisite: [top-bar-nav-depth-3.md](https://github.com/LongMorse/LongMorse/blob/main/docs/plans/top-bar-nav-depth-3.md); `full` vs. `nt` controlled by a per-Work setting) so switching translations preserves the exact week, day, and reading (`canonicalUnitKey: "w01-d1/<readingId>"` .. `"w52-d5/<readingId>"`).

--------------------------------------------------------------------------------

## Complete 2027 Schedule (Aligned Weeks 1–52)

### Week 1 (Jan 3–9)

1. Genesis 1–2; Psalm 19; Mark 1
2. Gen 3–5; Mark 2
3. Gen 6–8; Psalm 104; Mark 3
4. Gen 9–11; Mark 4
5. Gen 12–15; Psalm 148; Mark 5

### Week 2 (Jan 10–16)

1. Genesis 16–18; Mark 6
2. Gen 19–20; Psalm 1; Mark 7
3. Gen 21–23; Psalm 107; Mark 8
4. Gen 24–25; Psalm 4; Mark 9
5. Gen 26–27; Mark 10

### Week 3 (Jan 17–23)

1. Genesis 28–29; Mark 11
2. Gen 30–31; Psalm 11; Mark 12
3. Gen 32–34; Psalm 145; Mark 13
4. Gen 35–37; Psalm 12; Mark 14
5. Gen 38–40; Mark 15

### Week 4 (Jan 24–30)

1. Genesis 41–42; Mark 16
2. Gen 43–44; Psalm 24; Galatians 1
3. Gen 45–46; Psalm 108; Gal 2
4. Gen 47–48; Psalm 25; Gal 3
5. Gen 49–50; Gal 4

### Week 5 (Jan 31–Feb 6)

1. Exodus 1–3; Gal 5
2. Ex 4–6; Gal 6
3. Ex 7–9; Psalm 105; Ephesians 1
4. Ex 10–12; Eph 2
5. Ex 13–15; Psalm 114; Eph 3

### Week 6 (Feb 7–13)

1. Exodus 16–18; Eph 4
2. Ex 19–21; Psalm 33; Eph 5
3. Ex 22–24; Psalm 109; Eph 6
4. Ex 25–27; Psalm 90; Philippians 1
5. Ex 28–31; Philippians 2

### Week 7 (Feb 14–20)

1. Exodus 32–34; Philippians 3
2. Exodus 35–37; Psalm 26; Phil 4
3. Exodus 38–40; Hebrews 1
4. Leviticus 1–3; Psalm 27; Heb 2
5. Lev 4–7; Heb 3

### Week 8 (Feb 21–27)

1. Leviticus 8–11; Ps 110; Hebrews 4
2. Lev 12–14; Psalm 111; Heb 5
3. Lev 15–18; Psalm 31; Heb 6
4. Lev 19–20; Heb 7
5. Lev 21–23; Heb 8

### Week 9 (Feb 28–Mar 6)

1. Lev 24–25; Psalm 81; Hebrews 9
2. Lev 26–27; Psalm 112; Heb 10
3. Numbers 1–2; Psalm 64; Heb 11
4. Num 3–5; Heb 12
5. Num 6–7; Heb 13

### Week 10 (Mar 7–13)

1. Numbers 8–11; Colossians 1
2. Num 12–14; Psalm 28; Col 2
3. Num 15–18; Psalm 113; Col 3
4. Num 19–21; Col 4
5. Num 22–25; Luke 1

### Week 11 (Mar 14–20)

1. Numbers 26–29; Luke 2
2. Num 30–33; Psalm 35; Luke 3
3. Num 34–36; Luke 4
4. Deuteronomy 1–3; Ps 36; Luke 5
5. Deut 4–5; Luke 6

### Week 12 (Mar 21–27)

1. Deuteronomy 6–9; Luke 7
2. Deut 10–14; Psalm 5; Luke 8
3. Deut 15–18; Psalm 115; Luke 9
4. Deut 19–22; Psalm 6; Luke 10
5. Deut 23–26; Luke 11

### Week 13 (Mar 28–Apr 3)

1. Deut 27–31; Luke 12
2. Deut 32–34; Psalm 13; Luke 13
3. Joshua 1–4; Psalm 143; Luke 14
4. Joshua 5–8; Psalm 14; Luke 15
5. Joshua 9–13; Luke 16

### Week 14 (Apr 4–10)

1. Joshua 14–17; Luke 17
2. Josh 18–21; Psalm 15; Luke 18
3. Josh 22–24; Psalm 116; Luke 19
4. Judges 1–3; Psalm 16; Luke 20
5. Judges 4–6; Luke 21

### Week 15 (Apr 11–17)

1. Judges 7–8; Luke 22
2. Judges 9–11; Psalm 17; Luke 23
3. Judges 12–16; Psalm 146; Luke 24
4. Judges 17–18; Psalm 21; Acts 1
5. Judges 19–21; Acts 2

### Week 16 (Apr 18–24)

1. Ruth 1–2; Acts 3
2. Ruth 3–4; Psalm 37; Acts 4
3. 1 Samuel 1–2; Psalm 120; Acts 5
4. 1 Sam 3–5; Psalm 23; Acts 6
5. 1 Sam 6–8; Acts 7

### Week 17 (Apr 25–May 1)

1. 1 Samuel 9–10; Acts 8
2. 1 Sam 11–13; Psalm 38; Acts 9
3. 1 Sam 14; Psalm 124; Acts 10
4. 1 Sam 15–16; 1 Chr 1; Ps 39; Acts 11
5. 1 Sam 17; 1 Chr 2; Acts 12

### Week 18 (May 2–8)

1. 1 Sam 18–19; 1 Chr 3; Ps 59; Acts 13
2. 1 Sam 20; 1 Chr 4; Ps 56, 57, 142; Acts 14
3. 1 Sam 21–22; 1 Chr 5; Ps 52; Acts 15
4. 1 Sam 23–24; 1 Chr 6; Ps 54; Acts 16
5. 1 Sam 25; 1 Chr 7; Acts 17

### Week 19 (May 9–15)

1. 1 Sam 26–27; 1 Chr 8; Acts 18
2. 1 Sam 28–29; 1 Chr 9; Acts 19
3. 1 Sam 30–31; 1 Chr 10; Acts 20
4. 2 Sam 1–2; 1 Chr 11; Ps 96, 106; Acts 21
5. 2 Sam 3–5; 1 Chr 12; Ps 122; Acts 22

### Week 20 (May 16–22)

1. 2 Sam 6; 1 Chr 13; Ps 60; Acts 23
2. 1 Chron 14–16; Acts 24
3. 2 Sam 7–8; 1 Chr 17; Ps 132; Acts 25
4. 2 Sam 9–10; 1 Chr 18–19; Ps 89; Acts 26
5. 2 Sam 11–12; 1 Chr 20; Ps 51, 32; Acts 27

### Week 21 (May 23–29)

1. 2 Samuel 13–14; Acts 28
2. 2 Sam 15–17; Psalms 3, 63; Romans 1
3. 2 Sam 18–20; Psalm 34; Romans 2
4. 2 Sam 21–23; Psalm 18; Romans 3
5. 2 Sam 24; 1 Chr 21; Romans 4

### Week 22 (May 30–Jun 5)

1. 1 Chron 22–25; Psalm 78; Rom 5
2. 1 Kings 1; 1 Chr 26–28; Rom 6
3. 1 Kings 2; 1 Chr 29; Rom 7
4. 1 Kings 3; 2 Chr 1; Ps 42; Rom 8
5. 1 Kings 4; Prov 1–2; Ps 43; Rom 9

### Week 23 (Jun 6–12)

1. Proverbs 3–5; Romans 10
2. Proverbs 6–7; Psalm 7; Rom 11
3. Proverbs 8–10; Psalm 144; Rom 12
4. Proverbs 11–13; Psalm 8; Rom 13
5. Proverbs 14–15; Rom 14

### Week 24 (Jun 13–19)

1. Proverbs 16–18; Romans 15
2. Proverbs 19–21; Ps 40; Rom 16
3. Proverbs 22–23; Ps 117; 1 Thess 1
4. Proverbs 24–25; Ps 41; 1 Thess 2
5. Proverbs 26–28; 1 Thess 3

### Week 25 (Jun 20–26)

1. Proverbs 29–31; 1 Thess 4
2. Song of Sol 1–3; Ps 72; 1 Thess 5
3. Song of Sol 4–6; 2 Thess 1
4. Song of Sol 7–8; Ps 127; 2 Thess 2
5. 1 Kings 5; 2 Chr 2; 2 Thess 3

### Week 26 (Jun 27–Jul 3)

1. 1 Kings 6; 2 Chron 3; 1 Timothy 1
2. 1 Kings 7; 2 Chr 4; Ps 44; 1 Tim 2
3. 1 Kings 8; Psalm 30; 1 Tim 3
4. 2 Chr 5–7; Psalm 121; 1 Tim 4
5. 1 Kings 9; 2 Chr 8; 1 Tim 5

### Week 27 (Jul 4–10)

1. 1 Kings 10–11; 2 Chr 9; 1 Tim 6
2. Ecclesiastes 1–3; Ps 45; 2 Tim 1
3. Eccl 4–6; Ps 125; 2 Tim 2
4. Eccl 7–9; Ps 46; 2 Tim 3
5. Eccl 10–12; 2 Tim 4

### Week 28 (Jul 11–17)

1. 1 Kings 12; 2 Chr 10–11; Titus 1
2. 1 Kin 13–14; 2 Chr 12; Ps 47; Titus 2
3. 1 Kin 15; 2 Chr 13–14; Titus 3
4. 2 Chr 15–16; 1 Kin 16; Philemon
5. 1 Kin 17–18; Ps 119; Jude

### Week 29 (Jul 18–24)

1. 1 Kin 19–21; 2 Chr 17; Ps 129; Matt 1
2. 1 Kings 22; 2 Chr 18; Matt 2
3. 2 Chr 19–20; 2 Kin 1; Ps 20; Matt 3
4. 2 Kings 2–3; Ps 48; Matt 4
5. 2 Kings 4–6; Matt 5

### Week 30 (Jul 25–31)

1. 2 Kings 7–8; 2 Chr 21; Matt 6
2. 2 Kings 9–10; Psalm 49; Matt 7
3. 2 Chr 22–23; 2 Kin 11; Ps 131; Matt 8
4. 2 Chr 24; 2 Kin 12; Ps 50; Matt 9
5. Joel 1–3; Matt 10

### Week 31 (Aug 1–7)

1. Jonah 1–4; Matthew 11
2. 2 Kings 13–14; 2 Chr 25; Ps 53; Matt 12
3. Amos 1–3; Matt 13
4. Amos 4–6; Psalm 55; Matt 14
5. Amos 7–9; Matt 15

### Week 32 (Aug 8–14)

1. Hosea 1–3; Matthew 16
2. Hosea 4–6; Psalm 58; Matt 17
3. Hosea 7–10; Matt 18
4. Hosea 11–13; Matt 19
5. Hosea 14; 2 Chr 26–27; Ps 61; Matt 20

### Week 33 (Aug 15–21)

1. 2 Kings 15–16; Matthew 21
2. Isaiah 1–3; Psalm 9; Matthew 22
3. Isaiah 4–6; Matthew 23
4. Micah 1–4; Psalm 10; Matthew 24
5. Micah 5–7; Matthew 25

### Week 34 (Aug 22–28)

1. Isaiah 7–10; Psalm 22; Matt 26
2. Isa 11–13; Ps 118; Matt 27
3. Isa 14–16; Matt 28
4. Isa 17–19; Ps 62; 1 Corinthians 1
5. Isa 20–22; 1 Corinthians 2

### Week 35 (Aug 29–Sep 4)

1. Isaiah 23–25; 1 Corinthians 3
2. Isa 26–29; Psalm 65; 1 Cor 4
3. Isa 30–32; 1 Cor 5
4. Isa 33–35; 1 Cor 6
5. 2 Chr 28; 2 Kings 17; Ps 66; 1 Cor 7

### Week 36 (Sep 5–11)

1. 2 Chr 29–31; 1 Corinthians 8
2. 2 Kings 18–19; 2 Chr 32; Ps 67; 1 Cor 9
3. Isaiah 36–37; Ps 123; 1 Cor 10
4. 2 Kings 20; Isa 38–40; Ps 68; 1 Cor 11
5. Isa 41–44; 1 Cor 12

### Week 37 (Sep 12–18)

1. Isaiah 45–48; 1 Corinthians 13
2. Isa 49–52; Psalm 69; 1 Cor 14
3. Isa 53–55; Psalm 128; 1 Cor 15
4. Isa 56–59; Psalm 70; 1 Cor 16
5. Isa 60–63; 2 Cor 1

### Week 38 (Sep 19–25)

1. Isaiah 64–66; 2 Corinthians 2
2. 2 Kings 21; 2 Chr 33; Ps 71; 2 Cor 3
3. Nahum 1–3; Psalm 149; 2 Cor 4
4. 2 Kings 22–23; Psalm 73; 2 Cor 5
5. 2 Chr 34–35; 2 Cor 6

### Week 39 (Sep 26–Oct 2)

1. Habakkuk 1–3; 2 Corinthians 7
2. Zephaniah 1–3; Psalm 74; 2 Cor 8
3. Jeremiah 1–4; Psalm 130; 2 Cor 9
4. Jer 5–7; Psalm 75; 2 Cor 10
5. Jer 8–10; 2 Cor 11

### Week 40 (Oct 3–9)

1. Jeremiah 11–13; 2 Corinthians 12
2. Jer 14–16; Psalm 76; 2 Cor 13
3. Jer 17–20; James 1
4. Jer 22, 23, 26; Psalm 77; James 2
5. Jer 25, 35, 36, 45; Ps 133; James 3

### Week 41 (Oct 10–16)

1. Jeremiah 27, 28, 29, 24; James 4
2. Jer 37, 21, 34; Psalm 79; James 5
3. Jer 30–33; 1 Peter 1
4. Jer 38, 39, 52; 1 Pet 2
5. 2 Kin 24–25; 2 Chr 36; Ps 126; 1 Pet 3

### Week 42 (Oct 17–23)

1. Lamentations 1–5; Ps 137; 1 Pet 4
2. Obadiah; Jer 40–42; Ps 147; 1 Pet 5
3. Jeremiah 43, 44, 46; 2 Peter 1
4. Jer 47, 48, 49; Ps 80; 2 Peter 2
5. Jer 50–51; 2 Peter 3

### Week 43 (Oct 24–30)

1. Ezekiel 1–3; John 1
2. Ezekiel 4–6; Psalm 82; John 2
3. Ezekiel 7–9; John 3
4. Ezekiel 10–12; Psalm 83; John 4
5. Ezekiel 13–15; Psalm 136; John 5

### Week 44 (Oct 31–Nov 6)

1. Ezekiel 16–18; John 6
2. Ezekiel 19–21; Psalm 84; John 7
3. Ezekiel 22–24; Psalm 134; John 8
4. Ezekiel 25–27; Psalm 85; John 9
5. Ezekiel 28–30; John 10

### Week 45 (Nov 7–13)

1. Ezekiel 31–33; John 11
2. Ezekiel 34–36; Psalm 86; John 12
3. Ezekiel 37–39; Psalm 87; John 13
4. Ezekiel 40–42; John 14
5. Ezekiel 43–45; Psalm 135; John 15

### Week 46 (Nov 14–20)

1. Ezekiel 46–48; John 16
2. Daniel 1–3; Psalm 88; John 17
3. Daniel 4–6; John 18
4. Daniel 7–9; Psalm 91; John 19
5. Daniel 10–12; John 20

### Week 47 (Nov 21–27)

1. Ezra 1–2; John 21
2. Ezra 3–4; Psalm 92; 1 John 1
3. Haggai; Zechariah 1; Ps 138; 1 John 2
4. Zechariah 2–5; Psalm 93; 1 John 3
5. Zechariah 6–8; 1 John 4

### Week 48 (Nov 28–Dec 4)

1. Zechariah 9–11; 1 John 5
2. Zechariah 12–14; Psalm 94; 2 John
3. Ezra 5–6; Psalm 95; 3 John
4. Esther 1–3; Psalm 139; Revelation 1
5. Esther 4–6; Revelation 2

### Week 49 (Dec 5–11)

1. Esther 7–10; Revelation 3
2. Ezra 7–10; Psalm 97; Revelation 4
3. Nehemiah 1–3; Revelation 5
4. Neh 4–6; Psalm 98; Revelation 6
5. Neh 7–9; Psalm 140; Revelation 7

### Week 50 (Dec 12–18)

1. Neh 10–13; Revelation 8
2. Malachi; Psalm 2; Revelation 9
3. Job 1–3; Psalm 29; Revelation 10
4. Job 4–7; Psalm 99; Revelation 11
5. Job 8–11; Revelation 12

### Week 51 (Dec 19–25)

1. Job 12–14; Psalm 100; Revelation 13
2. Job 15–17; Revelation 14
3. Job 18–20; Psalm 141; Revelation 15
4. Job 21–23; Psalm 101; Revelation 16
5. Job 24–27; Revelation 17

### Week 52 (Dec 26–Jan 1)

1. Job 28–30; Revelation 18
2. Job 31–33; Psalm 102; Revelation 19
3. Job 34–36; Revelation 20
4. Job 37–39; Psalm 103; Revelation 21
5. Job 40–42; Psalm 150; Revelation 22
