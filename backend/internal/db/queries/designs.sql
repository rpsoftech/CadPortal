-- name: CreateDesign :one
INSERT INTO master_designs (code, name, category_id, size) VALUES ($1, $2, $3, $4) RETURNING *;

-- name: GetDesignByID :one
SELECT * FROM master_designs WHERE id = $1 AND deleted_at IS NULL;

-- name: GetDesignByCode :one
SELECT * FROM master_designs WHERE deleted_at IS NULL
  AND (code = $1 OR id = (SELECT design_id FROM design_code_history WHERE lower(old_code) = lower($1)))
ORDER BY code = $1 DESC LIMIT 1;

-- name: UpdateDesign :one
UPDATE master_designs SET name = $2, category_id = $3, size = $4
WHERE id = $1 AND deleted_at IS NULL
RETURNING *;

-- name: SoftDeleteDesign :execrows
UPDATE master_designs SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL;

-- name: ClearDesignTags :exec
DELETE FROM design_tags WHERE design_id = $1;

-- name: AddDesignTag :exec
INSERT INTO design_tags (design_id, tag_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: ListDesignTags :many
SELECT t.* FROM tags t JOIN design_tags dt ON dt.tag_id = t.id
WHERE dt.design_id = $1 ORDER BY t.tag_group, t.name;

-- name: ListDesigns :many
-- Weight and stone filters apply to the selected metal (metal_code) and stone code (stone_code_id) and are
-- computed here, on the fly, from the seats and the stone size matrix (the cache only holds the baseline
-- code): carats = round(sum(count x carats_per_stone), 4); stone_g = round(carats x 0.200, 3);
-- gross = round(net + carats x 0.200, 3); stone % = round(carats x 0.200 / gross x 100, 2).
-- Flexible seats use the chosen code, locked seats their own; a missing matrix row makes carats, stone_g,
-- gross and stone % NULL (never 0). A design matches if at least one of its variations satisfies every
-- filter; the card shows the first such variation (one with stone data preferred).
-- calc_needed is true when any metal, weight or stone filter or sort is requested; stone_needed when the
-- stone figures are needed to filter or order (gross range, stone %, sort by gross or stone %): otherwise
-- the stone sums are only computed for the page rows (ListDesignVariationFigures), which keeps a plain
-- metal selection cheap. Without stone_needed the shown variation is the first one passing the net filters.
SELECT d.*, c.name AS category_name,
    ARRAY(SELECT t.name FROM design_tags dt JOIN tags t ON t.id = dt.tag_id
          WHERE dt.design_id = d.id ORDER BY t.tag_group, t.name)::text[] AS tag_names,
    (SELECT count(*) FROM cad_variations cv WHERE cv.design_id = d.id AND cv.deleted_at IS NULL)::int AS variation_count,
    -- the cover photo (or, failing that, the first photo) for the catalog card
    (SELECT m.thumb_key FROM design_media m WHERE m.design_id = d.id AND m.kind = 'image'
       AND (m.variation_id IS NULL OR EXISTS (SELECT 1 FROM cad_variations mv WHERE mv.id = m.variation_id AND mv.deleted_at IS NULL))
     ORDER BY m.is_cover DESC, m.variation_id NULLS FIRST, m.position, m.id LIMIT 1) AS cover_thumb_key,
    to_jsonb(rep) AS shown,   -- the shown variation's figures as JSON; NULL when no variation qualifies
    count(*) OVER ()::bigint AS total_count   -- matches before LIMIT/OFFSET, for pagination
FROM master_designs d
JOIN categories c ON c.id = d.category_id
LEFT JOIN LATERAL (
    SELECT v.id AS variation_id, v.code AS variation_code, w.net_weight_g AS net_g,
           st.carats, g.stone_g, g.gross_g, p.stone_pct
    FROM cad_variations v
    JOIN variation_metal_weights w ON w.variation_id = v.id
    JOIN metals m ON m.id = w.metal_id
    CROSS JOIN LATERAL (
        SELECT CASE WHEN NOT sqlc.arg('stone_needed')::bool OR sqlc.narg('stone_code_id')::bigint IS NULL THEN NULL
                    WHEN bool_or(sm.size_mm IS NULL) THEN NULL
                    ELSE round(COALESCE(sum(s.stone_count * sm.carats_per_stone), 0), 4) END AS carats
        FROM variation_stone_seats s
        LEFT JOIN stone_size_matrix sm ON sm.size_mm = s.size_mm
             AND sm.stone_code_id = COALESCE(s.locked_stone_code_id, sqlc.narg('stone_code_id')::bigint)
        WHERE sqlc.arg('stone_needed')::bool AND s.variation_id = v.id
    ) st
    CROSS JOIN LATERAL (
        SELECT round(st.carats * 0.200, 3) AS stone_g, round(w.net_weight_g + st.carats * 0.200, 3) AS gross_g
    ) g
    CROSS JOIN LATERAL (
        SELECT CASE WHEN g.gross_g > 0 THEN round(st.carats * 0.200 / g.gross_g * 100, 2) END AS stone_pct
    ) p
    WHERE sqlc.arg('calc_needed')::bool
      AND v.design_id = d.id AND v.deleted_at IS NULL
      AND (sqlc.narg('metal_code')::text IS NULL OR m.code = sqlc.narg('metal_code'))
      AND (sqlc.narg('min_net_wt')::numeric IS NULL OR w.net_weight_g >= sqlc.narg('min_net_wt'))
      AND (sqlc.narg('max_net_wt')::numeric IS NULL OR w.net_weight_g <= sqlc.narg('max_net_wt'))
      AND (sqlc.narg('min_gross_wt')::numeric IS NULL OR g.gross_g >= sqlc.narg('min_gross_wt'))
      AND (sqlc.narg('max_gross_wt')::numeric IS NULL OR g.gross_g <= sqlc.narg('max_gross_wt'))
      AND (sqlc.narg('min_stone_pct')::numeric IS NULL OR p.stone_pct >= sqlc.narg('min_stone_pct'))
      AND (sqlc.narg('max_stone_pct')::numeric IS NULL OR p.stone_pct <= sqlc.narg('max_stone_pct'))
      AND (sqlc.narg('max_stone_cts')::numeric IS NULL OR v.baseline_stone_carats <= sqlc.narg('max_stone_cts'))
    ORDER BY (st.carats IS NOT NULL) DESC, v.seq, m.id
    LIMIT 1
) rep ON true
WHERE d.deleted_at IS NULL
  -- q is pre-escaped by the service with '!' as the LIKE escape character
  AND (sqlc.narg('q')::text IS NULL
       OR d.code ILIKE '%' || sqlc.narg('q') || '%' ESCAPE '!'
       OR d.name ILIKE '%' || sqlc.narg('q') || '%' ESCAPE '!'
       OR d.id IN (SELECT h.design_id FROM design_code_history h WHERE h.old_code ILIKE sqlc.narg('q') ESCAPE '!'))
  AND (sqlc.narg('category_id')::bigint IS NULL OR d.category_id = sqlc.narg('category_id'))
  AND (cardinality(sqlc.arg('tag_ids')::bigint[]) = 0 OR NOT EXISTS (
        SELECT 1 FROM unnest(sqlc.arg('tag_ids')::bigint[]) AS want(id)
        WHERE NOT EXISTS (SELECT 1 FROM design_tags dt WHERE dt.design_id = d.id AND dt.tag_id = want.id)))
  AND (NOT sqlc.arg('calc_needed')::bool OR rep.variation_id IS NOT NULL)
ORDER BY
  (CASE WHEN sqlc.arg('sort')::text = 'net_asc' THEN rep.net_g END) ASC NULLS LAST,
  (CASE WHEN sqlc.arg('sort')::text = 'net_desc' THEN rep.net_g END) DESC NULLS LAST,
  (CASE WHEN sqlc.arg('sort')::text = 'gross_asc' THEN rep.gross_g END) ASC NULLS LAST,
  (CASE WHEN sqlc.arg('sort')::text = 'gross_desc' THEN rep.gross_g END) DESC NULLS LAST,
  (CASE WHEN sqlc.arg('sort')::text = 'stone_pct_asc' THEN rep.stone_pct END) ASC NULLS LAST,
  (CASE WHEN sqlc.arg('sort')::text = 'stone_pct_desc' THEN rep.stone_pct END) DESC NULLS LAST,
  d.code
LIMIT sqlc.arg('lim') OFFSET sqlc.arg('off');

-- name: NextVariationSeq :one
SELECT COALESCE(MAX(seq), 0)::int + 1 FROM cad_variations WHERE design_id = $1;

-- name: CreateVariation :one
INSERT INTO cad_variations (design_id, seq, code, base_volume_mm3, base_ref_weight_g, base_ref_metal_id)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetVariation :one
SELECT * FROM cad_variations WHERE id = $1 AND deleted_at IS NULL;

-- name: GetVariationForUpdate :one
SELECT * FROM cad_variations WHERE id = $1 AND deleted_at IS NULL FOR UPDATE;

-- name: ListVariationsByDesign :many
SELECT * FROM cad_variations WHERE design_id = $1 AND deleted_at IS NULL ORDER BY seq;

-- name: ListAllVariationIDs :many
SELECT id FROM cad_variations WHERE deleted_at IS NULL ORDER BY id;

-- name: SoftDeleteVariation :one
-- The row keeps its seats, base input and file references so it can be restored; it is hidden
-- everywhere by deleted_at. Its code and seq stay taken (NextVariationSeq counts it).
UPDATE cad_variations SET deleted_at = now(), purge_after = sqlc.narg('purge_after')
WHERE id = $1 AND deleted_at IS NULL RETURNING *;

-- name: GetDeletedVariationForUpdate :one
SELECT * FROM cad_variations WHERE id = $1 AND deleted_at IS NOT NULL FOR UPDATE;

-- name: RestoreVariation :one
UPDATE cad_variations SET deleted_at = NULL, purge_after = NULL
WHERE id = $1 AND deleted_at IS NOT NULL RETURNING *;

-- name: ListDeletedVariations :many
SELECT v.id, v.code, v.deleted_at, v.purge_after, d.id AS design_id, d.code AS design_code,
       d.name AS design_name, d.deleted_at AS design_deleted_at,
       (v.file_3dm_key IS NOT NULL OR v.file_stl_key IS NOT NULL)::bool AS has_files
FROM cad_variations v JOIN master_designs d ON d.id = v.design_id
WHERE v.deleted_at IS NOT NULL ORDER BY v.deleted_at DESC, v.id DESC;

-- name: ClaimExpiredVariations :many
-- Deleted variations whose time is up. SKIP LOCKED keeps a purge from colliding with a restore.
SELECT * FROM cad_variations
WHERE deleted_at IS NOT NULL AND purge_after IS NOT NULL AND purge_after <= now()
ORDER BY purge_after LIMIT 50 FOR UPDATE SKIP LOCKED;

-- name: HardDeleteVariation :exec
-- Seats, weights and photo rows go with the row (ON DELETE CASCADE).
DELETE FROM cad_variations WHERE id = $1 AND deleted_at IS NOT NULL;

-- name: ListMediaForPurgedVariation :many
SELECT * FROM design_media WHERE variation_id = $1;

-- name: UpdateVariationBaseInput :one
UPDATE cad_variations
SET base_volume_mm3 = $2, base_ref_weight_g = $3, base_ref_metal_id = $4
WHERE id = $1 AND deleted_at IS NULL
RETURNING *;

-- name: UpdateVariationBaseline :exec
UPDATE cad_variations SET baseline_stone_carats = $2, baseline_gross_weight_g = $3 WHERE id = $1;

-- name: ListVariationSeats :many
SELECT s.id, s.variation_id, s.position, s.size_mm, s.stone_count,
       s.locked_stone_code_id, sc.code AS locked_code
FROM variation_stone_seats s
LEFT JOIN stone_codes sc ON sc.id = s.locked_stone_code_id
WHERE s.variation_id = $1
ORDER BY s.position;

-- name: ListMatrixAll :many
SELECT m.size_mm, sc.code AS stone_code, m.carats_per_stone
FROM stone_size_matrix m JOIN stone_codes sc ON sc.id = m.stone_code_id;

-- name: DeleteVariationWeights :exec
DELETE FROM variation_metal_weights WHERE variation_id = $1;

-- name: UpsertVariationWeight :exec
INSERT INTO variation_metal_weights (variation_id, metal_id, net_weight_g, gross_weight_g)
VALUES ($1, $2, $3, $4)
ON CONFLICT (variation_id, metal_id) DO UPDATE
SET net_weight_g = EXCLUDED.net_weight_g, gross_weight_g = EXCLUDED.gross_weight_g;

-- name: ListVariationWeights :many
SELECT w.variation_id, w.metal_id, m.code AS metal_code, w.net_weight_g, w.gross_weight_g
FROM variation_metal_weights w JOIN metals m ON m.id = w.metal_id
WHERE w.variation_id = $1
ORDER BY m.code;

-- name: DeleteVariationSeats :exec
DELETE FROM variation_stone_seats WHERE variation_id = $1;

-- name: InsertSeat :exec
INSERT INTO variation_stone_seats (variation_id, position, size_mm, stone_count, locked_stone_code_id)
VALUES ($1, $2, $3, $4, $5);

-- name: CloneSeats :exec
INSERT INTO variation_stone_seats (variation_id, position, size_mm, stone_count, locked_stone_code_id)
SELECT sqlc.arg('target_id')::bigint, src.position, src.size_mm, src.stone_count, src.locked_stone_code_id
FROM variation_stone_seats src WHERE src.variation_id = sqlc.arg('source_id');

-- name: MatrixRowExists :one
SELECT EXISTS (SELECT 1 FROM stone_size_matrix WHERE size_mm = $1 AND stone_code_id = $2);

-- name: SetVariationFile3dm :exec
UPDATE cad_variations
SET file_3dm_sha256 = $2, file_3dm_key = $3, file_3dm_name = $4, file_3dm_size_bytes = $5
WHERE id = $1;

-- name: SetVariationFileStl :exec
UPDATE cad_variations
SET file_stl_sha256 = $2, file_stl_key = $3, file_stl_name = $4, file_stl_size_bytes = $5
WHERE id = $1;

-- name: FindVariationCodeBySha3dm :one
SELECT code, (deleted_at IS NOT NULL)::bool AS deleted FROM cad_variations WHERE file_3dm_sha256 = $1;

-- name: FindVariationCodeByShaStl :one
SELECT code, (deleted_at IS NOT NULL)::bool AS deleted FROM cad_variations WHERE file_stl_sha256 = $1;

-- name: ListDesignVariationFigures :many
-- Per-variation figures of one metal for the given designs, with the stone weight of the chosen stone code
-- computed as in ListDesigns (stone figures null when a matrix row is missing, or no code is chosen). The
-- service folds them into the card figures and min/max ranges.
SELECT sv.design_id,
       jsonb_build_object('variation_id', sv.id, 'variation_code', sv.code, 'net_g', w.net_weight_g,
           'carats', st.carats, 'stone_g', g.stone_g, 'gross_g', g.gross_g, 'stone_pct', p.stone_pct) AS figures
FROM cad_variations sv
JOIN variation_metal_weights w ON w.variation_id = sv.id
JOIN metals m ON m.id = w.metal_id
CROSS JOIN LATERAL (
    SELECT CASE WHEN sqlc.narg('stone_code_id')::bigint IS NULL THEN NULL::numeric
                WHEN bool_or(sm.size_mm IS NULL) THEN NULL
                ELSE round(COALESCE(sum(s.stone_count * sm.carats_per_stone), 0), 4) END AS carats
    FROM variation_stone_seats s
    LEFT JOIN stone_size_matrix sm ON sm.size_mm = s.size_mm
         AND sm.stone_code_id = COALESCE(s.locked_stone_code_id, sqlc.narg('stone_code_id')::bigint)
    WHERE s.variation_id = sv.id
) st
CROSS JOIN LATERAL (
    SELECT round(st.carats * 0.200, 3) AS stone_g, round(w.net_weight_g + st.carats * 0.200, 3) AS gross_g
) g
CROSS JOIN LATERAL (
    SELECT CASE WHEN g.gross_g > 0 THEN round(st.carats * 0.200 / g.gross_g * 100, 2) ELSE NULL::numeric END AS stone_pct
) p
WHERE m.code = sqlc.arg('code')::text AND sv.design_id = ANY(sqlc.arg('design_ids')::bigint[]) AND sv.deleted_at IS NULL
ORDER BY sv.design_id, sv.seq;

-- name: ClearVariationFile3dm :exec
UPDATE cad_variations
SET file_3dm_sha256 = NULL, file_3dm_key = NULL, file_3dm_name = NULL, file_3dm_size_bytes = NULL
WHERE id = $1;

-- name: ClearVariationFileStl :exec
UPDATE cad_variations
SET file_stl_sha256 = NULL, file_stl_key = NULL, file_stl_name = NULL, file_stl_size_bytes = NULL
WHERE id = $1;

-- name: ListExistingDesignCodes :many
-- Codes already taken, deleted designs and earlier numbers included (they stay reserved). Capitals do
-- not count.
SELECT code FROM master_designs WHERE lower(code) = ANY(SELECT lower(c) FROM unnest($1::text[]) AS c)
UNION ALL
SELECT old_code FROM design_code_history WHERE lower(old_code) = ANY(SELECT lower(c) FROM unnest($1::text[]) AS c);

-- name: ListDesignExportRows :many
-- One row per variation, plus one row for a design that has none, in the same shape the
-- import reads. Tags are "Group:Name" joined by ';' so they never depend on a name being unique.
SELECT d.code, d.name, c.name AS category_name,
    COALESCE((SELECT string_agg(t.tag_group || ':' || t.name, ';' ORDER BY t.tag_group, t.name)
              FROM design_tags dt JOIN tags t ON t.id = dt.tag_id
              WHERE dt.design_id = d.id), '')::text AS tags,
    v.seq AS variation_seq,
    v.base_volume_mm3, v.base_ref_weight_g,
    COALESCE(m.code, '')::text AS ref_metal
FROM master_designs d
JOIN categories c ON c.id = d.category_id
LEFT JOIN cad_variations v ON v.design_id = d.id AND v.deleted_at IS NULL
LEFT JOIN metals m ON m.id = v.base_ref_metal_id
WHERE d.deleted_at IS NULL
ORDER BY d.code, v.seq NULLS FIRST;

-- name: ListAllVariationsForRecalc :many
-- Locks every variation (NO KEY UPDATE: edits of a variation wait, foreign-key checks do not) in id order,
-- so the full rebuild and a seat edit take the variation row before its weight rows, always.
SELECT * FROM cad_variations ORDER BY id FOR NO KEY UPDATE;

-- name: ListAllSeatsForRecalc :many
SELECT s.variation_id, s.size_mm, s.stone_count, sc.code AS locked_code
FROM variation_stone_seats s
LEFT JOIN stone_codes sc ON sc.id = s.locked_stone_code_id
ORDER BY s.variation_id, s.position;

-- name: DesignIDByOldCode :one
-- The design an earlier number now belongs to (capitals do not count).
SELECT design_id FROM design_code_history WHERE lower(old_code) = lower($1);

-- name: ListDesignCodeHistory :many
SELECT h.id, h.old_code, h.new_code, h.changed_at, COALESCE(u.email, '')::text AS changed_by_email
FROM design_code_history h LEFT JOIN users u ON u.id = h.changed_by
WHERE h.design_id = $1 ORDER BY h.id DESC;

-- name: OtherDesignCodeTaken :one
-- Whether another design has this number now or had it before, deleted designs included.
SELECT (EXISTS (SELECT 1 FROM master_designs d WHERE lower(d.code) = lower(@code::text) AND d.id <> @design_id::bigint)
    OR EXISTS (SELECT 1 FROM design_code_history h WHERE lower(h.old_code) = lower(@code::text) AND h.design_id <> @design_id::bigint))::boolean AS taken;

-- name: SetDesignCode :one
UPDATE master_designs SET code = @code, updated_at = now() WHERE id = @id AND deleted_at IS NULL RETURNING *;

-- name: ForgetOwnOldCode :exec
-- A design that goes back to one of its own earlier numbers: that number is current again.
DELETE FROM design_code_history WHERE design_id = @design_id AND lower(old_code) = lower(@code);

-- name: AddDesignCodeHistory :exec
INSERT INTO design_code_history (design_id, old_code, new_code, changed_by) VALUES (@design_id, @old_code, @new_code, @changed_by);

-- name: RenameDesignVariations :exec
-- Variation codes follow the design's number: LR001-V1 becomes <new>-V1.
UPDATE cad_variations SET code = @code::text || '-V' || seq WHERE design_id = @design_id;

-- name: VariationCodesTaken :one
-- Whether a variation of another design already has a code the renamed variations would take.
SELECT EXISTS (SELECT 1 FROM cad_variations v WHERE v.design_id <> @design_id::bigint
    AND lower(v.code) IN (SELECT lower(@code::text || '-V' || w.seq) FROM cad_variations w WHERE w.design_id = @design_id::bigint));

-- name: RenameExhibitionOrderLines :execrows
-- Stall order lines follow the design to its new number, so slips and factory orders print the new one.
UPDATE exhibition_order_lines SET design_code = @code WHERE design_id = @design_id;
