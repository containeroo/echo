-- Reserve room for more HOT updates while the indexed scheduler deadline stays unchanged.
-- Existing pages adopt this gradually without a blocking table rewrite.
ALTER TABLE signal_state SET (fillfactor = 70);
