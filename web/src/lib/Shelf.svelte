<!-- The home page's own artwork: posters, and an empty one for what comes next. -->
<div class="shelf" aria-hidden="true">
	<svg viewBox="0 0 200 300">
		<rect width="200" height="300" fill="#e8c9b0" />
		<circle cx="66" cy="78" r="34" fill="#f7ead9" />
		<path d="M0 210 70 120 128 196 158 160 200 214V300H0Z" fill="#7d8f8a" />
		<path d="M0 256 52 206 112 262 160 226 200 258V300H0Z" fill="#3f5654" />
	</svg>
	<svg viewBox="0 0 200 300">
		<rect width="200" height="300" fill="#4a3a63" />
		<g transform="rotate(-18 100 128)" fill="none" stroke="#f4e3cf" stroke-width="7">
			<ellipse cx="100" cy="128" rx="84" ry="17" />
			<circle cx="100" cy="128" r="50" fill="#e9b872" stroke="none" />
			<path d="M50 128a50 50 0 0 0 100 0Z" fill="#d28a5c" stroke="none" />
			<path d="M16 128a84 17 0 0 0 168 0" />
		</g>
		<g fill="#f4e3cf">
			<circle cx="34" cy="42" r="3" /><circle cx="160" cy="58" r="4" /><circle
				cx="46"
				cy="230"
				r="4"
			/><circle cx="146" cy="254" r="3" /><circle cx="104" cy="214" r="2" />
		</g>
	</svg>
	<svg viewBox="0 0 200 300">
		<rect width="200" height="300" fill="#2f6f73" />
		<g stroke="#8fc0b8" stroke-width="3">
			<path
				d="M30 10 14 58M78 0 58 60M126 16 112 58M178 6 158 66M24 210 10 252M186 200 170 248M44 262 34 292M160 268 152 292"
			/>
		</g>
		<path
			d="M100 142V238a14 14 0 0 0 28 0"
			fill="none"
			stroke="#f3e4c8"
			stroke-width="7"
			stroke-linecap="round"
		/>
		<path
			d="M22 158a78 78 0 0 1 156 0q-13-13-26 0-13-13-26 0-13-13-26 0-13-13-26 0-13-13-26 0-13-13-26 0Z"
			fill="#d9573f"
		/>
		<path d="M74 158q4-54 26-78 22 24 26 78-13-13-26 0-13-13-26 0Z" fill="#ef7f5f" />
	</svg>
	<svg viewBox="0 0 200 300">
		<rect width="200" height="300" fill="#e3a83b" />
		<path d="M36 300V176L46 118 82 146H118L154 118 164 176V300Z" fill="#2a2230" />
		<g fill="#f6e7c4">
			<ellipse cx="74" cy="194" rx="15" ry="12" /><ellipse cx="126" cy="194" rx="15" ry="12" />
		</g>
		<g fill="#2a2230">
			<ellipse cx="76" cy="194" rx="4" ry="11" /><ellipse cx="124" cy="194" rx="4" ry="11" />
		</g>
		<path d="M93 214h14l-7 8Z" fill="#e88f8f" />
		<g stroke="#f6e7c4" stroke-width="2">
			<path d="M60 220 24 212M60 228 26 234M140 220 176 212M140 228 174 234" />
		</g>
	</svg>
	<svg viewBox="0 0 200 300">
		<rect width="200" height="300" fill="#23314f" />
		<circle cx="146" cy="62" r="28" fill="#f3e4c8" />
		<path d="M0 196 60 150 124 190 200 138V300H0Z" fill="#35486e" />
		<rect y="212" width="200" height="50" fill="#c9d3cf" />
		<rect y="244" width="200" height="7" fill="#d9573f" />
		<g fill="#f0b95a">
			<rect x="8" y="221" width="26" height="17" /><rect
				x="42"
				y="221"
				width="26"
				height="17"
			/><rect x="76" y="221" width="26" height="17" /><rect
				x="110"
				y="221"
				width="26"
				height="17"
			/><rect x="144" y="221" width="26" height="17" /><rect
				x="178"
				y="221"
				width="26"
				height="17"
			/>
		</g>
		<rect y="262" width="200" height="38" fill="#161f35" />
	</svg>
	<svg viewBox="0 0 200 300">
		<rect width="200" height="300" fill="#f0dcc0" />
		<circle cx="100" cy="136" r="62" fill="#d9573f" />
		<path d="M0 176q25-22 50 0t50 0 50 0 50 0V300H0Z" fill="#4f9a98" />
		<path d="M-25 212q25-22 50 0t50 0 50 0 50 0 50 0V300H-25Z" fill="#2f6f73" />
		<path d="M0 250q25-22 50 0t50 0 50 0 50 0V300H0Z" fill="#23464f" />
	</svg>
	<div class="next-slot" lang="ja">次</div>
</div>

<style>
	.shelf {
		display: flex;
		justify-content: flex-end;
		gap: clamp(10px, 1.4vw, 18px);
		margin-top: 8px;
		/* The empty poster lines up with the content's right edge; the rest run off the left. */
		padding-right: max(var(--gutter), calc((100vw - 1296px) / 2 + var(--gutter)));
		overflow: hidden;
	}
	.shelf > * {
		flex: none;
		height: clamp(188px, 27vw, 340px);
		aspect-ratio: 2 / 3;
		border-radius: 4px;
	}
	.next-slot {
		display: grid;
		place-items: center;
		border: 3px solid var(--next);
		color: var(--next);
		font: clamp(64px, 10vw, 124px) / 1 var(--display);
	}
</style>
