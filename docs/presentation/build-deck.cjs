const pptxgen = require('/tmp/timetable-pptx/node_modules/pptxgenjs');

const pptx = new pptxgen();
pptx.layout = 'LAYOUT_WIDE';
pptx.author = 'Gleb Anisimov, Artem Kostrov';
pptx.subject = 'Timetable project overview';
pptx.title = 'Timetable';
pptx.lang = 'en-US';
pptx.theme = { headFontFace: 'Calibri', bodyFontFace: 'Calibri', lang: 'en-US' };

const C = {
  ink: '15243A',
  ink2: '25364D',
  slate: '53657B',
  muted: '718198',
  canvas: 'F7F9FC',
  white: 'FFFFFF',
  teal: '087F78',
  mint: 'D9F2EC',
  gold: 'F3B546',
  paleBlue: 'E8EEF7',
  cell: 'E8EDF3',
};
const ST = pptx.ShapeType;

function text(slide, value, x, y, w, h, options = {}) {
  slide.addText(value, {
    x, y, w, h,
    fontFace: 'Calibri',
    fontSize: 18,
    color: C.ink,
    margin: 0,
    valign: 'mid',
    fit: 'shrink',
    isTextBox: true,
    ...options,
  });
}

function rect(slide, x, y, w, h, fill, rounded = false) {
  slide.addShape(rounded ? ST.roundRect : ST.rect, {
    x, y, w, h,
    rectRadius: 0.12,
    line: { color: fill, transparency: 100 },
    fill: { color: fill },
  });
}

function scheduleGrid(slide, x, y, scale = 1, dark = false) {
  const days = ['MON', 'TUE', 'WED', 'THU', 'FRI'];
  const left = 0.62 * scale;
  const cw = 0.7 * scale;
  const rh = 0.4 * scale;
  const gap = 0.1 * scale;
  days.forEach((day, i) => text(slide, day, x + left + i * (cw + gap), y, cw, 0.17 * scale, {
    fontSize: 8 * scale, bold: true, color: dark ? 'B9C9D9' : C.muted, align: 'center', charSpacing: 0.35,
  }));
  for (let r = 0; r < 4; r += 1) {
    text(slide, ['08:30', '10:10', '12:20', '14:00'][r], x, y + 0.43 * scale + r * (rh + gap), left - 0.08 * scale, 0.16 * scale, {
      fontSize: 7 * scale, color: dark ? 'A6B7C9' : C.muted, align: 'right',
    });
    for (let c = 0; c < 5; c += 1) {
      const fill = (r === 0 && c === 0) || (r === 1 && c === 2) || (r === 3 && c === 1)
        ? C.teal
        : (r === 2 && c === 4) ? C.gold : (dark ? '2D4058' : C.cell);
      rect(slide, x + left + c * (cw + gap), y + 0.4 * scale + r * (rh + gap), cw, rh, fill, true);
    }
  }
}

// Slide 1 — Project title
{
  const slide = pptx.addSlide();
  slide.background = { color: C.ink };
  rect(slide, 7.18, 0.66, 5.42, 5.84, '1E3048', true);
  text(slide, 'A WEEK AT A GLANCE', 7.62, 1.03, 4.3, 0.24, {
    fontSize: 10, bold: true, color: 'AFC1D2', charSpacing: 1.3,
  });
  scheduleGrid(slide, 7.58, 1.6, 1.2, true);
  text(slide, 'UNIVERSITY SCHEDULING', 0.8, 1.45, 5.7, 0.28, {
    fontSize: 11, bold: true, color: C.gold, charSpacing: 1.5,
  });
  text(slide, 'Timetable', 0.76, 2.12, 5.9, 0.85, {
    fontSize: 50, bold: true, color: C.white,
  });
  text(slide, 'A system for university\nschedule planning.', 0.82, 3.2, 5.5, 1.1, {
    fontSize: 27, color: 'D5E0EA', valign: 'top',
  });
  text(slide, 'B24-782-2', 0.83, 6.48, 4, 0.2, {
    fontSize: 10, color: '9FB4C9', charSpacing: 0.8,
  });
  slide.addNotes('Timetable is a university schedule planning project. The calendar is an illustrative, anonymized graphic.');
}

// Slide 2 — Two core parts
{
  const slide = pptx.addSlide();
  slide.background = { color: C.canvas };
  text(slide, 'Two parts. One system.', 0.72, 0.65, 11.8, 0.65, {
    fontSize: 34, bold: true, color: C.ink,
  });

  // Create card
  rect(slide, 0.72, 1.75, 5.72, 4.55, C.white, true);
  text(slide, '01', 1.08, 2.1, 0.55, 0.28, { fontSize: 13, bold: true, color: C.teal });
  text(slide, 'Create the schedule', 1.08, 2.58, 4.9, 0.5, {
    fontSize: 25, bold: true, color: C.ink,
  });
  text(slide, 'Build a university timetable.', 1.08, 3.17, 4.9, 0.33, {
    fontSize: 16, color: C.slate,
  });
  scheduleGrid(slide, 1.08, 4.0, 0.82, false);

  // Visualize card
  rect(slide, 6.88, 1.75, 5.72, 4.55, C.white, true);
  text(slide, '02', 7.24, 2.1, 0.55, 0.28, { fontSize: 13, bold: true, color: C.teal });
  text(slide, 'Visualize the schedule', 7.24, 2.58, 4.95, 0.5, {
    fontSize: 25, bold: true, color: C.ink,
  });
  text(slide, 'See the plan clearly.', 7.24, 3.17, 4.9, 0.33, {
    fontSize: 16, color: C.slate,
  });
  // Simple week-view illustration
  const wx = 7.24;
  ['WEEK 1', 'WEEK 2', 'WEEK 3'].forEach((label, i) => {
    const x = wx + i * 1.58;
    text(slide, label, x, 4.05, 1.38, 0.2, { fontSize: 10, bold: true, color: C.muted, align: 'center' });
    rect(slide, x, 4.43, 1.38, 1.16, i === 1 ? C.paleBlue : C.mint, true);
    rect(slide, x + 0.18, 4.65, 1.02, 0.18, i === 1 ? 'C9D5E5' : 'A9DCD1', true);
    rect(slide, x + 0.18, 4.94, i === 1 ? 0.64 : 0.84, 0.18, i === 1 ? 'C9D5E5' : C.teal, true);
    rect(slide, x + 0.18, 5.23, 0.74, 0.18, i === 1 ? 'C9D5E5' : '73BFB2', true);
  });
  slide.addNotes('The project has two central parts: creating a university timetable and visualizing the result.');
}

// Slide 3 — Creating a schedule
{
  const slide = pptx.addSlide();
  slide.background = { color: C.canvas };
  text(slide, 'Turn academic data into a timetable.', 0.72, 0.65, 12, 0.65, {
    fontSize: 32, bold: true, color: C.ink,
  });

  const chips = [
    ['COURSES', 0.92, 2.15, C.paleBlue],
    ['GROUPS', 2.62, 2.15, C.mint],
    ['TEACHERS', 0.92, 3.05, C.mint],
    ['ROOMS', 2.62, 3.05, C.paleBlue],
  ];
  chips.forEach(([label, x, y, fill]) => {
    rect(slide, x, y, 1.48, 0.58, fill, true);
    text(slide, label, x + 0.08, y + 0.18, 1.32, 0.18, {
      fontSize: 10, bold: true, color: C.ink2, align: 'center', charSpacing: 0.4,
    });
  });

  // Inputs flow into a single schedule grid.
  slide.addShape(ST.chevron, {
    x: 4.43, y: 2.66, w: 0.62, h: 0.55,
    line: { color: 'B7C4D2', transparency: 100 },
    fill: { color: 'B7C4D2' },
  });
  rect(slide, 5.34, 2.48, 1.34, 0.92, C.ink, true);
  text(slide, 'CREATE', 5.44, 2.81, 1.14, 0.2, {
    fontSize: 12, bold: true, color: C.white, align: 'center', charSpacing: 0.75,
  });
  slide.addShape(ST.chevron, {
    x: 6.85, y: 2.66, w: 0.62, h: 0.55,
    line: { color: 'B7C4D2', transparency: 100 },
    fill: { color: 'B7C4D2' },
  });
  rect(slide, 7.72, 1.78, 4.67, 3.54, C.white, true);
  scheduleGrid(slide, 7.98, 2.25, 0.95, false);
  text(slide, 'ONE COORDINATED PLAN', 8.0, 4.75, 4.1, 0.22, {
    fontSize: 10, bold: true, color: C.teal, align: 'center', charSpacing: 0.8,
  });
  slide.addNotes('The schedule creation view is an illustrative, anonymized diagram.');
}

// Slide 4 — Visualizing a schedule
{
  const slide = pptx.addSlide();
  slide.background = { color: C.canvas };
  text(slide, 'See the schedule at a glance.', 0.72, 0.65, 12, 0.65, {
    fontSize: 34, bold: true, color: C.ink,
  });
  text(slide, 'One plan. Clear views.', 0.76, 1.42, 6.2, 0.32, {
    fontSize: 17, color: C.slate,
  });

  rect(slide, 0.72, 2.12, 6.48, 3.88, C.white, true);
  scheduleGrid(slide, 1.04, 2.52, 1.05, false);

  text(slide, 'EXPLORE BY', 7.78, 2.36, 3.5, 0.22, {
    fontSize: 10, bold: true, color: C.teal, charSpacing: 1.1,
  });
  const views = [
    ['GROUP', C.mint],
    ['TEACHER', C.paleBlue],
    ['WEEK', 'FFF1D6'],
  ];
  views.forEach(([label, fill], i) => {
    const y = 2.92 + i * 0.92;
    rect(slide, 7.78, y, 3.7, 0.62, fill, true);
    text(slide, label, 8.05, y + 0.2, 3.15, 0.2, {
      fontSize: 12, bold: true, color: C.ink2, charSpacing: 0.5,
    });
  });
  slide.addNotes('The visualization view is an illustrative, anonymized diagram.');
}

// Slide 5 — Thank you
{
  const slide = pptx.addSlide();
  slide.background = { color: C.ink };
  const colors = [C.teal, '34485F', '34485F', C.gold, '34485F', C.teal, '34485F', '34485F', C.teal];
  colors.forEach((fill, i) => rect(slide, 9.0 + (i % 3) * 0.88, 1.4 + Math.floor(i / 3) * 0.88, 0.7, 0.7, fill, true));
  text(slide, 'Thank you for\nyour attention', 0.82, 1.75, 7.8, 1.65, {
    fontSize: 42, bold: true, color: C.white, valign: 'top',
  });
  text(slide, 'B24-782-2', 0.86, 4.75, 3.2, 0.28, {
    fontSize: 12, bold: true, color: C.gold, charSpacing: 0.9,
  });
  text(slide, 'Gleb Anisimov  ·  Artem Kostrov', 0.86, 5.28, 6.5, 0.45, {
    fontSize: 22, bold: true, color: C.white,
  });
  slide.addNotes('Presented by B24-782-2 students Gleb Anisimov and Artem Kostrov.');
}

pptx.writeFile({ fileName: 'docs/presentation/timetable-project.pptx' });
