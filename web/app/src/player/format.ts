// Labels for the player's panels and the title page's track list. The logic is the SDK's
// (shared with the TV app); here it is bound to this app's language and texts.
import { createPlayerFormat } from "@yomiwatch/sdk/player/format";
import type { AudioTrack } from "@yomiwatch/sdk/api/types";
import { lang, t } from "../i18n";

export const { languageName, channelsLabel, codecLabel, audioDetail, subtitleDetail, playbackInfo, speedLabel } = createPlayerFormat({ lang, t });

/** One line for the title page's list: "English 5.1", "English stereo" (the channel word in lowercase there). */
export const audioLabel = (a: AudioTrack) => `${languageName(a.language)} ${channelsLabel(a.channels).toLocaleLowerCase()}`;
