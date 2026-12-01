// Hands the browser a file to save: a text the screen built, or a Blob the
// gateway answered. The object URL is released on the next turn: revoking it
// right after click() cancels the download in some browsers.
export function saveText(name: string, content: string | Blob, type = 'text/plain'): void {
  const url = URL.createObjectURL(typeof content === 'string' ? new Blob([content], { type }) : content);
  const a = document.createElement('a');
  a.href = url;
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 0);
}
