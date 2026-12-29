ALTER TABLE "gb_channel" ADD COLUMN "address" TEXT NULL CHECK ("address" IS NULL OR length("address") <= 512);
