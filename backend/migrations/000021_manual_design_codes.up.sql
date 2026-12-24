-- Design codes may now be typed by hand, uploaded or sent through the API (e.g. Lakshmiji-1-1),
-- beside the automatic prefix + number. Two codes that differ only in capitals are the same
-- code: QR labels and people do not tell them apart.
CREATE UNIQUE INDEX master_designs_code_ci_key ON master_designs (lower(code));
