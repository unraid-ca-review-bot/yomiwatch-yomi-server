-- Version 32: a finished movie or episode keeps its position at the end,
-- so a position before the end means "in progress", also for one that was
-- watched before (watching it again). Rows that counted as watched at the
-- end or the end credits (from 80 % on) are moved to the end.
UPDATE progress SET position_s = duration_s
WHERE watched = 1 AND duration_s > 0 AND position_s >= 0.8 * duration_s;
