-- PR-2230 (Q1): the languages a store offers besides its primary language.
-- ?lang= and Accept-Language pick only among language and these; '{}' = the
-- primary language only.
ALTER TABLE stores
    ADD COLUMN extra_languages TEXT[] NOT NULL DEFAULT '{}';
