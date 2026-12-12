// The name of a segment source: chapters and audio analysis are Yomi's own
// and translated; a provider keeps the name the server gives.
import { t } from "./i18n";

export function segmentSourceLabel(id: string, name: string): string {
  return id === "chapters" ? t("segments.chapters") : id === "audio" ? t("segments.audio") : name;
}
