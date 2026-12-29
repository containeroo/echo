import { raw } from "./secret-references";
export type OffsetRange = [number, number];
export function selectionOffsets(
  surface: HTMLElement,
  fallback: OffsetRange,
): OffsetRange {
  const selection = window.getSelection();
  if (
    !selection?.rangeCount ||
    !surface.contains(selection.anchorNode) ||
    !surface.contains(selection.focusNode)
  )
    return fallback;
  const range = selection.getRangeAt(0);
  const offset = (node: Node, index: number) => {
    const prefix = document.createRange();
    prefix.selectNodeContents(surface);
    prefix.setEnd(node, index);
    return raw(prefix.cloneContents()).length; // count the reference syntax, not the visible chip text
  };
  return [
    offset(range.startContainer, range.startOffset),
    offset(range.endContainer, range.endOffset),
  ];
}

export function placeCaret(surface: HTMLElement, offset: number) {
  const range = document.createRange();
  for (const node of surface.childNodes) {
    const length = raw(node).length;
    if (offset <= length) {
      if (node.nodeType === Node.TEXT_NODE) range.setStart(node, offset);
      else if (offset === 0)
        range.setStartBefore(node); // chips are atomic: the caret cannot enter their contents
      else range.setStartAfter(node);
      range.collapse(true);
      const selection = window.getSelection();
      selection?.removeAllRanges();
      selection?.addRange(range);
      return;
    }
    offset -= length;
  }
  range.selectNodeContents(surface);
  range.collapse(false);
  window.getSelection()?.removeAllRanges();
  window.getSelection()?.addRange(range);
}
