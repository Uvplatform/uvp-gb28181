IF COL_LENGTH(N'dbo.gb_channel', N'address') IS NULL
  ALTER TABLE [dbo].[gb_channel] ADD [address] NVARCHAR(512) NULL;
