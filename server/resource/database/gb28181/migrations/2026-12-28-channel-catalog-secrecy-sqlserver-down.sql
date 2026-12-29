IF COL_LENGTH(N'dbo.gb_channel', N'secrecy') IS NOT NULL
  ALTER TABLE [dbo].[gb_channel] DROP COLUMN [secrecy];
