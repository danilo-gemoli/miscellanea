run-handcrafted-bootsector:
	$(xxd -rp boot-sect-handcrafted.txt boot-sect-handcrafted.raw && qemu-system-x86_64 boot-handcrafted.raw)
.PHONY: run-handcrafted-bootsector

run-program:
	$(shell nasm -f bin -o $(PROGRAM).raw $(PROGRAM).asm && qemu-system-x86_64 $(PROGRAM).raw)
.PHONY: run-program

book:
	$(shell papers doc/os-dev_building_an_os_from_scratch.pdf &)
.PHONY: book