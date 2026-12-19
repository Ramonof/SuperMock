-- Run with sqlcmd in a disposable inventory database with login reader already created.
CREATE USER reader FOR LOGIN reader
GO
CREATE VIEW dbo.[Stock View] AS SELECT * FROM (VALUES(1,N'box',CAST(9007199254740993.05 AS decimal(19,2)),CAST(1 AS bit),CAST(NULL AS nvarchar(12))),(2,N'crate',CAST(3.25 AS decimal(19,2)),CAST(0 AS bit),N'low')) AS x([id],[name],[price],[active],[note])
GO
GRANT SELECT ON dbo.[Stock View] TO reader
GO
CREATE VIEW dbo.Oversized AS SELECT REPLICATE(CAST('x' AS varchar(max)),2097153) AS payload
GO
GRANT SELECT ON dbo.Oversized TO reader
GO
