ALTER TABLE "gb_channel" ADD COLUMN "download_speed" TEXT NULL CHECK ("download_speed" IS NULL OR length("download_speed") <= 64);
