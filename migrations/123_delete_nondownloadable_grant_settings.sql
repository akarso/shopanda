-- A grant override on a product that is not downloadable is hidden from
-- export and would apply again if the product later becomes downloadable.
--
-- Run this file only after every serving process rejects a non-downloadable
-- grant-settings PUT. Stop the previous serve and worker processes before
-- migrate on this release. A previous process still running can insert a
-- row after this DELETE.
DELETE FROM downloadable_grant_settings AS s
USING products AS p
WHERE s.product_id = p.id
  AND p.type <> 'downloadable';
