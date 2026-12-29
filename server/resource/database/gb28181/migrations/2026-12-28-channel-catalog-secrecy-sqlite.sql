ALTER TABLE "gb_channel" ADD COLUMN "secrecy" INTEGER NULL CHECK ("secrecy" IS NULL OR typeof("secrecy") = 'integer');
