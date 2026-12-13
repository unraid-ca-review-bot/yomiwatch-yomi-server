-- Version 31: picture_text, the ranges (milliseconds, media time) where text
-- is burned into the bottom of the picture of a file, as [[fromMs,toMs],…];
-- result ok or error. size and mtime are the file's at the analysis: when
-- they differ from files, the file is analysed again.
CREATE TABLE picture_text (
    file_id    INTEGER PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE,
    size       INTEGER NOT NULL,
    mtime      INTEGER NOT NULL,
    checked_at INTEGER NOT NULL,
    result     TEXT NOT NULL,
    ranges     TEXT NOT NULL DEFAULT '[]'
);
