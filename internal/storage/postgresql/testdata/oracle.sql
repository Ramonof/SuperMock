-- Run as a fixture administrator in an isolated FREEPDB1 with a READER login.
CREATE VIEW reader."Stock View" AS
  SELECT 1 AS "id", 'box' AS "name", 9007199254740993.05 AS "price", CAST(NULL AS VARCHAR2(12)) AS "note" FROM dual
  UNION ALL SELECT 2, 'crate', 3.25, 'low' FROM dual;
CREATE VIEW reader."Oversized" AS SELECT RPAD(TO_CLOB('x'),2097153,'x') AS payload FROM dual;
CREATE VIEW reader."preview_rows" AS SELECT LEVEL AS "id" FROM dual CONNECT BY LEVEL <= 20;
CREATE VIEW reader."available_stock" AS SELECT 'box' AS "sku", 7.25 AS "price", CAST(NULL AS VARCHAR2(12)) AS "note" FROM dual;
