---
title: Local AI finally arrived on my old desktop
slug: local-ai-finally-arrived-on-my-old-desktop
date: 2026-12-28
publish_date: 2026-12-28
tags: ai, sysadmin
description: I'm running Qwen4 35B A3B at 256k context and 80+ tok/sec on a 3070 with 8 GB of VRAM, and it's good enough for my day job.
cover_image: local-ai-tmux.webp
---

I have a desktop with a 3070, 8 GB of VRAM, and 32 GB of DDR4, and for the first time I'm running a local model on it that I'd use for real work. It's Qwen4 35B A3B with a 256k context at a pretty steady 80+ tok/sec. I didn't buy anything for this, it's the same hardware that was running 9B models a few months ago.

The exact model is [Qwen4-35B-A3B-Uncensored-Heretic-v3](https://huggingface.co/OS-Software/Qwen4-35B-A3B-Uncensored-Heretic-v3-GGUF) at UD-IQ4_XS. Heretic is a tool that takes the refusals out of a model, and going by the model card this one went from refusing 206 of 208 test prompts to refusing 2.

## Making it fit

The download is 32 GB, so it obviously doesn't fit on the card. It's a mixture of experts model though, 40 layers with 256 small experts each, and it only uses a few of them for any one token. [Strata](https://github.com/Niko1221/Strata) keeps the busy ones in VRAM and the rest in RAM, so I have 1,228 of the 10,240 on the card.

Out of the box I was getting something like 40 tok/sec. This is most of what I run now:

```shell
strata launch --family qwen4-35b-a3b --model ud-iq4_xs \
    --model-path ~/models --custom-label qwen4-heretic \
    --context 256k --kv int8 --vision off --drafting dflash2 \
    --set expert-cache=1228 --set kv-resident=16384 \
    --set draft-conf=0.5 --set pcie-frac=0.20 \
    --set STRATA_RAM_KEEP_GIB=0 --set STRATA_RESIDENT_HEADROOM_GIB=2
```

The two RAM settings helped a lot, since Strata was holding back 7 to 8 GB and reading some experts off my SSD instead. DFlash2 is a tiny draft model that guesses the next few tokens for the big one to check, and that was the other big jump. Pinning `pcie-frac` stops it from getting stuck at around 56 tok/sec if the CPU happens to be busy when it starts. I'm on WSL so I also had to turn on huge pages, and without them it runs at about 60% speed.

I'm still tweaking it, and the whole setup is in [taproot](https://github.com/overshard/taproot/tree/main/pi-term) if you have a similar card and want to copy it.

## It doesn't know much

What I've found lacking is mostly built in knowledge and not capability. Artificial Analysis has the stock model at [about 19% accuracy](https://artificialanalysis.ai/models/qwen4-35b-a3b) on their knowledge test, so if you ask it for facts from memory you're going to have a bad time.

I use [pi](https://pi.dev) as the harness and it's really easy to extend, so I had the model build its own extensions. It wrote one for memory and one that drives a real Brave browser, which it does all its searching and research with. I steered and had Claude review the code, but Qwen wrote them. Now it looks things up before it answers and I consistently get good results that aren't made up.

I don't trust the knowledge built into frontier models either and I have Claude do much the same thing, so this isn't much of a change for me.

The bigger change is my prompting. I got lazy with the frontier models since you can throw half a thought at them and they'll work it out. With this one I have to give it one piece at a time, say what I want the result to look like, and have it check its work in a fresh session. It takes a bit more time and thought but I'm getting frontier results out of it.

## Is local 11 months behind?

About 11 months ago was when I first thought the frontier models were good enough to use for my day job, and that was Opus 4.5 at the time. My local model feels like that to me now, and it's the first one I'd use for my day job too.

So does that mean local models are about 11 months behind the frontier? I don't know, that's one person going off of feel, and today's frontier has moved well past both of them. If it does hold up though then what I'm using from Anthropic today would be running on my desktop around next Thanksgiving, which is kind of wild to think about.

I'm happy with it either way. It doesn't preach to me about the ethics of security testing my own software, and there's no corporation that can decide I'm not allowed to do something or take it away from me. I still use Claude for plenty, but I can sleep at night knowing I have local AI that'll do what I ask it to.
