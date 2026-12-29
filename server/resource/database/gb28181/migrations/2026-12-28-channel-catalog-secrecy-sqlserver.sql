IF COL_LENGTH(N'dbo.gb_channel', N'secrecy') IS NULL
  ALTER TABLE [dbo].[gb_channel] ADD [secrecy] SMALLINT NULL;
