IF COL_LENGTH(N'dbo.gb_channel', N'register_way') IS NULL
  ALTER TABLE [dbo].[gb_channel] ADD [register_way] SMALLINT NULL;
