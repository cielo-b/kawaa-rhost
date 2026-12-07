-- A saved buyer can be renamed and removed, as long as nothing was sold to them or paid by them under
-- that name (the API checks); the name and its key change together.
GRANT UPDATE (name, name_key) ON buyers TO kawaa_app;
GRANT DELETE ON buyers TO kawaa_app;
